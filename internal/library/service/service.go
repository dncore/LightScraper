// Package service orchestrates LightScraper's library workflow: scanning ROM
// folders, provider-driven metadata scraping, media caching, non-destructive
// gamelist updates, and library health analysis. It is the boundary used by
// the desktop application bindings.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/dncore/lightscraper/internal/library/health"
	"github.com/dncore/lightscraper/internal/library/scanner"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/tasks"
)

// Task types registered by the service.
const (
	TaskScan   = "scan"
	TaskScrape = "scrape"
	TaskApply  = "apply"
)

// Settings keys.
const (
	SettingROMRoot      = "rom_root"
	SettingScanIssues   = "scan:issues"
	SettingScanSummary  = "scan:summary"
	SettingApplySummary = "apply:last_summary"
)

var (
	ErrNoROMRoot         = errors.New("library: no ROM root directory configured")
	ErrNothingToScrape   = errors.New("library: no ROMs need scraping")
	ErrNothingToApply    = errors.New("library: no matched ROMs to apply")
	ErrCandidateNotFound = errors.New("library: candidate not found for ROM")
)

// Options configures a Service.
type Options struct {
	Repo       *store.Repository
	Tasks      *tasks.Manager
	Providers  *provider.Registry
	Downloader *media.Downloader
	Cache      *media.Cache
	Logger     *slog.Logger
	Clock      func() time.Time
}

// Service implements the library application workflow.
type Service struct {
	repo       *store.Repository
	tasks      *tasks.Manager
	providers  *provider.Registry
	downloader *media.Downloader
	cache      *media.Cache
	logger     *slog.Logger
	clock      func() time.Time
}

// New creates a Service and registers its task handlers.
func New(opts Options) (*Service, error) {
	if opts.Repo == nil {
		return nil, errors.New("library: repository is required")
	}
	if opts.Tasks == nil {
		return nil, errors.New("library: task manager is required")
	}
	if opts.Providers == nil {
		opts.Providers = provider.NewRegistry()
	}
	if opts.Cache == nil {
		return nil, errors.New("library: media cache is required")
	}
	if opts.Downloader == nil {
		downloader, err := media.NewDownloader(media.DownloaderConfig{})
		if err != nil {
			return nil, err
		}
		opts.Downloader = downloader
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	s := &Service{
		repo:       opts.Repo,
		tasks:      opts.Tasks,
		providers:  opts.Providers,
		downloader: opts.Downloader,
		cache:      opts.Cache,
		logger:     opts.Logger,
		clock:      opts.Clock,
	}
	if err := opts.Tasks.Register(TaskScan, tasks.HandlerFunc(s.runScanTask)); err != nil {
		return nil, err
	}
	if err := opts.Tasks.Register(TaskScrape, tasks.HandlerFunc(s.runScrapeTask)); err != nil {
		return nil, err
	}
	if err := opts.Tasks.Register(TaskApply, tasks.HandlerFunc(s.runApplyTask)); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) nowString() string {
	return s.clock().UTC().Format(time.RFC3339Nano)
}

// SetROMRoot validates and stores the user's ROM library root directory.
func (s *Service) SetROMRoot(ctx context.Context, root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", ErrNoROMRoot
	}
	absolute, err := absPath(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("library: ROM root is not accessible: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("library: ROM root is not a directory")
	}
	if err := s.repo.SetSetting(ctx, SettingROMRoot, absolute); err != nil {
		return "", err
	}
	return absolute, nil
}

// ROMRoot returns the configured ROM root or an empty string.
func (s *Service) ROMRoot(ctx context.Context) (string, error) {
	value, ok, err := s.repo.GetSetting(ctx, SettingROMRoot)
	if err != nil || !ok {
		return "", err
	}
	return value, nil
}

// scanPayload is stored in the task payload (no secrets).
type scanPayload struct {
	Root string `json:"root"`
}

// StartScan queues a full read-only scan of root. When root is empty the last
// configured root is used.
func (s *Service) StartScan(ctx context.Context, root string) (tasks.Task, error) {
	if strings.TrimSpace(root) == "" {
		existing, err := s.ROMRoot(ctx)
		if err != nil {
			return tasks.Task{}, err
		}
		if existing == "" {
			return tasks.Task{}, ErrNoROMRoot
		}
		root = existing
	}
	absolute, err := s.SetROMRoot(ctx, root)
	if err != nil {
		return tasks.Task{}, err
	}
	return s.tasks.Enqueue(ctx, TaskScan, scanPayload{Root: absolute})
}

func (s *Service) runScanTask(ctx context.Context, task tasks.Task, report tasks.Reporter) error {
	var payload scanPayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return fmt.Errorf("library: invalid scan payload: %w", err)
	}
	root := payload.Root
	if root == "" {
		var err error
		root, err = s.ROMRoot(ctx)
		if err != nil {
			return err
		}
	}
	if root == "" {
		return ErrNoROMRoot
	}
	if err := report.Progress(0, 1, "Scanning ROM library"); err != nil {
		return err
	}
	result, err := scanner.Scan(ctx, root)
	if err != nil {
		return err
	}
	if result.Cancelled {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return context.Canceled
	}
	summary, err := s.repo.ReplaceScan(ctx, result)
	if err != nil {
		return err
	}
	issuesJSON, _ := json.Marshal(result.Issues)
	_ = s.repo.SetSetting(ctx, SettingScanIssues, string(issuesJSON))
	summaryJSON, _ := json.Marshal(summary)
	_ = s.repo.SetSetting(ctx, SettingScanSummary, string(summaryJSON))
	message := fmt.Sprintf("Scanned %d systems and %d ROMs", summary.Systems, summary.ROMs)
	if summary.MissingROMs > 0 {
		message += fmt.Sprintf(" (%d previously known ROMs are missing)", summary.MissingROMs)
	}
	return report.Progress(1, 1, message)
}

// State is the aggregate state shown on the Library screen.
type State struct {
	ROMRoot      string              `json:"romRoot"`
	Systems      []store.System      `json:"systems"`
	Providers    []provider.Info     `json:"providers"`
	LatestTasks  []tasks.Task        `json:"latestTasks"`
	ScanIssues   []scanner.ScanIssue `json:"scanIssues,omitempty"`
	ScanSummary  *store.ScanSummary  `json:"scanSummary,omitempty"`
	ApplySummary *ApplySummary       `json:"applySummary,omitempty"`
}

// State returns the current aggregate library state.
func (s *Service) State(ctx context.Context) (State, error) {
	state := State{Systems: []store.System{}, Providers: s.providers.List(), LatestTasks: []tasks.Task{}}
	root, err := s.ROMRoot(ctx)
	if err != nil {
		return state, err
	}
	state.ROMRoot = root
	systems, err := s.repo.ListSystems(ctx, false)
	if err != nil {
		return state, err
	}
	if systems != nil {
		state.Systems = systems
	}
	latest, err := s.tasks.List(ctx, 10)
	if err == nil && latest != nil {
		state.LatestTasks = latest
	}
	if issuesJSON, ok, _ := s.repo.GetSetting(ctx, SettingScanIssues); ok && issuesJSON != "" {
		_ = json.Unmarshal([]byte(issuesJSON), &state.ScanIssues)
	}
	if summaryJSON, ok, _ := s.repo.GetSetting(ctx, SettingScanSummary); ok && summaryJSON != "" {
		var summary store.ScanSummary
		if json.Unmarshal([]byte(summaryJSON), &summary) == nil {
			state.ScanSummary = &summary
		}
	}
	if summaryJSON, ok, _ := s.repo.GetSetting(ctx, SettingApplySummary); ok && summaryJSON != "" {
		var summary ApplySummary
		if json.Unmarshal([]byte(summaryJSON), &summary) == nil {
			state.ApplySummary = &summary
		}
	}
	return state, nil
}

// ListSystems returns present systems.
func (s *Service) ListSystems(ctx context.Context) ([]store.System, error) {
	return s.repo.ListSystems(ctx, false)
}

// ListROMs returns a page of ROMs and the total count.
func (s *Service) ListROMs(ctx context.Context, filter store.ROMFilter) ([]store.ROM, int, error) {
	return s.repo.ListROMs(ctx, filter)
}

// ROMDetail is the review-screen view for one ROM.
type ROMDetail struct {
	ROM          store.ROM          `json:"rom"`
	MediaAssets  []store.MediaAsset `json:"mediaAssets"`
	Existing     map[string]string  `json:"existing,omitempty"`
	InGamelist   bool               `json:"inGamelist"`
	GamelistNote string             `json:"gamelistNote,omitempty"`
}

// GetROMDetail returns a ROM with its media assets and current gamelist fields.
func (s *Service) GetROMDetail(ctx context.Context, romID int64) (ROMDetail, error) {
	rom, err := s.repo.GetROM(ctx, romID)
	if err != nil {
		return ROMDetail{}, err
	}
	detail := ROMDetail{ROM: rom, MediaAssets: []store.MediaAsset{}}
	assets, err := s.repo.ListMediaAssets(ctx, romID)
	if err == nil && assets != nil {
		detail.MediaAssets = assets
	}
	existing, inGamelist, note := s.gamelistFieldsForROM(ctx, rom)
	detail.Existing = existing
	detail.InGamelist = inGamelist
	detail.GamelistNote = note
	return detail, nil
}

// ListApplyLog returns recent apply audit records.
func (s *Service) ListApplyLog(ctx context.Context, limit int) ([]store.ApplyLogEntry, error) {
	return s.repo.ListApplyLog(ctx, limit)
}

// CancelTask requests cancellation of a queued or running task.
func (s *Service) CancelTask(ctx context.Context, id int64) (tasks.Task, error) {
	return s.tasks.Cancel(ctx, id)
}

// Health analyzes the current library for actionable problems.
func (s *Service) Health(ctx context.Context) (health.Report, error) {
	return health.Analyze(ctx, health.Options{Repo: s.repo, Cache: s.cache, Now: s.clock})
}

// Task returns one task by ID.
func (s *Service) Task(ctx context.Context, id int64) (tasks.Task, error) {
	return s.tasks.Get(ctx, id)
}

// ListTasks returns recent tasks.
func (s *Service) ListTasks(ctx context.Context, limit int) ([]tasks.Task, error) {
	return s.tasks.List(ctx, limit)
}
