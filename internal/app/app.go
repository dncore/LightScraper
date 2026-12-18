package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/health"
	"github.com/dncore/lightscraper/internal/library/service"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/provider/screenscraper"
	"github.com/dncore/lightscraper/internal/tasks"
	"github.com/dncore/lightscraper/internal/version"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	// EventHeartbeat is emitted periodically to prove the Go background event
	// path to the frontend. It is deliberately not a task system.
	EventHeartbeat = "backend:heartbeat"
	// EventTask is emitted whenever a persistent task changes state/progress.
	EventTask = "library:task"

	defaultHeartbeatInterval = 2 * time.Second
	pingTimeout              = 5 * time.Second
	maxRecentTasks           = 20
	maxApplyLog              = 200
)

// Emitter is the small event surface the app needs. main wires it to the Wails
// runtime; tests can use a channel or recorder.
type Emitter func(ctx context.Context, event string, data ...any)

// Options contains the dependencies needed by App.
type Options struct {
	Store             *database.Store
	Logger            *slog.Logger
	Emitter           Emitter
	HeartbeatInterval time.Duration
	DataDir           string
	Providers         *provider.Registry
	Downloader        *media.Downloader
	Cache             *media.Cache
}

// App is the Wails-bound application service. Its exported methods form the
// desktop API used by the frontend.
type App struct {
	store             *database.Store
	library           *service.Service
	tasks             *tasks.Manager
	logger            *slog.Logger
	emit              Emitter
	heartbeatInterval time.Duration
	info              AppInfo

	mu     sync.Mutex
	cancel context.CancelFunc
	uiCtx  context.Context
	wg     sync.WaitGroup
}

// AppInfo is the frontend-facing application identity.
type AppInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"buildDate"`
}

// PingResult confirms that the Go backend and SQLite store are reachable.
type PingResult struct {
	Status        string `json:"status"`
	Message       string `json:"message"`
	Database      string `json:"database"`
	SchemaVersion int    `json:"schemaVersion"`
	GoVersion     string `json:"goVersion"`
}

// Heartbeat is the payload of EventHeartbeat.
type Heartbeat struct {
	Sequence int    `json:"sequence"`
	SentAt   string `json:"sentAt"`
	Version  string `json:"version"`
}

// ROMListResult is a page of ROMs with the total match count.
type ROMListResult struct {
	ROMs  []store.ROM `json:"roms"`
	Total int         `json:"total"`
}

// New constructs the application service and its persistent task manager.
func New(options Options) (*App, error) {
	if options.Store == nil {
		return nil, fmt.Errorf("database store is required")
	}
	if options.Logger == nil {
		return nil, fmt.Errorf("logger is required")
	}
	if options.Emitter == nil {
		return nil, fmt.Errorf("event emitter is required")
	}
	if options.HeartbeatInterval < 0 {
		return nil, fmt.Errorf("heartbeat interval cannot be negative")
	}
	if options.HeartbeatInterval == 0 {
		options.HeartbeatInterval = defaultHeartbeatInterval
	}

	if options.Providers == nil {
		client, err := screenscraper.New(screenscraper.ConfigFromEnv(os.Getenv))
		if err != nil {
			return nil, fmt.Errorf("configure ScreenScraper provider: %w", err)
		}
		options.Providers = provider.NewRegistry(client)
	}
	if options.Cache == nil {
		if options.DataDir == "" {
			return nil, fmt.Errorf("data directory or media cache is required")
		}
		cache, err := media.NewCache(filepath.Join(options.DataDir, "media"))
		if err != nil {
			return nil, err
		}
		options.Cache = cache
	}
	if options.Downloader == nil {
		downloader, err := media.NewDownloader(media.DownloaderConfig{})
		if err != nil {
			return nil, err
		}
		options.Downloader = downloader
	}

	current := version.Current()
	application := &App{
		store:             options.Store,
		logger:            options.Logger,
		emit:              options.Emitter,
		heartbeatInterval: options.HeartbeatInterval,
		info: AppInfo{
			Name:      current.Name,
			Version:   current.Version,
			Commit:    current.Commit,
			BuildDate: current.BuildDate,
		},
	}

	manager := tasks.New(options.Store.DB(), tasks.Options{
		Workers: 1,
		Logger:  options.Logger,
		Emitter: func(task tasks.Task) { application.emitTask(task) },
	})
	repo := store.New(options.Store.DB())
	library, err := service.New(service.Options{
		Repo:       repo,
		Tasks:      manager,
		Providers:  options.Providers,
		Downloader: options.Downloader,
		Cache:      options.Cache,
		Logger:     options.Logger,
	})
	if err != nil {
		return nil, err
	}
	application.tasks = manager
	application.library = library
	return application, nil
}

func (a *App) emitTask(task tasks.Task) {
	a.mu.Lock()
	ctx := a.uiCtx
	a.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	a.emit(ctx, EventTask, task)
}

// Startup is wired to the Wails OnStartup hook. It starts the persistent task
// manager (which recovers interrupted tasks) and the heartbeat demo event.
func (a *App) Startup(parent context.Context) {
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		a.logger.Warn("startup called more than once; ignoring")
		return
	}
	ctx, cancel := context.WithCancel(parent)
	a.cancel = cancel
	a.uiCtx = parent
	a.mu.Unlock()

	if err := a.tasks.Start(ctx); err != nil {
		a.logger.Error("start task manager", "error", err)
	}
	a.logger.Info("application started", "version", a.info.Version, "commit", a.info.Commit)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.runHeartbeat(ctx)
	}()
}

// Shutdown is wired to the Wails OnShutdown hook. It stops the task manager so
// running tasks are persisted as interrupted, then closes SQLite.
func (a *App) Shutdown(context.Context) {
	a.mu.Lock()
	cancel := a.cancel
	a.cancel = nil
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	a.tasks.Stop()
	a.wg.Wait()

	a.mu.Lock()
	a.uiCtx = nil
	a.mu.Unlock()

	if err := a.store.Close(); err != nil {
		a.logger.Error("close database", "error", err)
	}
	a.logger.Info("application stopped")
}

// GetAppInfo returns name and build metadata for the window header.
func (a *App) GetAppInfo() AppInfo {
	return a.info
}

// Ping checks the database and returns the current schema version.
func (a *App) Ping() (PingResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()

	if err := a.store.Ping(ctx); err != nil {
		return PingResult{}, fmt.Errorf("database unavailable: %w", err)
	}
	schemaVersion, err := a.store.SchemaVersion(ctx)
	if err != nil {
		return PingResult{}, fmt.Errorf("read schema version: %w", err)
	}
	return PingResult{
		Status:        "ok",
		Message:       "Backend connected",
		Database:      "ready",
		SchemaVersion: schemaVersion,
		GoVersion:     runtime.Version(),
	}, nil
}

func (a *App) runHeartbeat(ctx context.Context) {
	ticker := time.NewTicker(a.heartbeatInterval)
	defer ticker.Stop()

	sequence := 0
	for {
		select {
		case <-ctx.Done():
			a.logger.Debug("background event loop stopped")
			return
		case <-ticker.C:
			sequence++
			a.emit(ctx, EventHeartbeat, Heartbeat{
				Sequence: sequence,
				SentAt:   time.Now().UTC().Format(time.RFC3339),
				Version:  a.info.Version,
			})
		}
	}
}

// ChooseROMRoot opens the native directory picker. It returns an empty string
// when the user cancels.
func (a *App) ChooseROMRoot() (string, error) {
	a.mu.Lock()
	ctx := a.uiCtx
	a.mu.Unlock()
	if ctx == nil {
		return "", errors.New("application window is not ready")
	}
	return wailsruntime.OpenDirectoryDialog(ctx, wailsruntime.OpenDialogOptions{Title: "Choose ROM library root"})
}

// GetLibraryState returns the aggregate library state.
func (a *App) GetLibraryState() (service.State, error) {
	return a.library.State(context.Background())
}

// SetROMRoot validates and stores the ROM library root.
func (a *App) SetROMRoot(root string) (string, error) {
	return a.library.SetROMRoot(context.Background(), root)
}

// StartScan queues a library scan.
func (a *App) StartScan(root string) (tasks.Task, error) {
	return a.library.StartScan(context.Background(), root)
}

// StartScrape queues a metadata scrape.
func (a *App) StartScrape(opts service.ScrapeOptions) (tasks.Task, error) {
	return a.library.StartScrape(context.Background(), opts)
}

// StartApply queues a gamelist apply.
func (a *App) StartApply(opts service.ApplyOptions) (tasks.Task, error) {
	return a.library.StartApply(context.Background(), opts)
}

// CancelTask requests cancellation of a task.
func (a *App) CancelTask(id int64) (tasks.Task, error) {
	return a.library.CancelTask(context.Background(), id)
}

// ListSystems returns present systems.
func (a *App) ListSystems() ([]store.System, error) {
	return a.library.ListSystems(context.Background())
}

// ListROMs returns a page of ROMs matching the filter.
func (a *App) ListROMs(filter store.ROMFilter) (ROMListResult, error) {
	roms, total, err := a.library.ListROMs(context.Background(), filter)
	if err != nil {
		return ROMListResult{}, err
	}
	if roms == nil {
		roms = []store.ROM{}
	}
	return ROMListResult{ROMs: roms, Total: total}, nil
}

// GetROMDetail returns one ROM with media assets and current gamelist fields.
func (a *App) GetROMDetail(id int64) (service.ROMDetail, error) {
	return a.library.GetROMDetail(context.Background(), id)
}

// ResolveMatch applies a manually selected candidate to a ROM.
func (a *App) ResolveMatch(romID int64, candidateGameID string) (store.ROM, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return a.library.ResolveMatch(ctx, romID, candidateGameID)
}

// RejectMatch marks a ROM's match as rejected.
func (a *App) RejectMatch(romID int64) (store.ROM, error) {
	return a.library.RejectMatch(context.Background(), romID)
}

// GetHealth returns the library health report.
func (a *App) GetHealth() (health.Report, error) {
	return a.library.Health(context.Background())
}

// GetApplyLog returns recent apply audit records.
func (a *App) GetApplyLog(limit int) ([]store.ApplyLogEntry, error) {
	return a.library.ListApplyLog(context.Background(), limit)
}

// ListTasks returns recent tasks.
func (a *App) ListTasks(limit int) ([]tasks.Task, error) {
	if limit <= 0 || limit > maxRecentTasks {
		limit = maxRecentTasks
	}
	return a.library.ListTasks(context.Background(), limit)
}
