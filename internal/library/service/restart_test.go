package service

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/provider/mock"
	"github.com/dncore/lightscraper/internal/tasks"
)

// controlledProvider lets tests block Search calls, then release them or cancel.
type controlledProvider struct {
	id      string
	block   chan struct{} // when non-nil, Search waits for this channel or ctx
	started chan string
	mu      sync.Mutex
	closed  bool
}

func newControlledProvider(id string) *controlledProvider {
	return &controlledProvider{id: id, block: make(chan struct{}), started: make(chan string, 16)}
}

func (p *controlledProvider) closeBlock() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.block)
	}
}

func (p *controlledProvider) Info() provider.Info {
	return provider.Info{ID: p.id, Name: "Controlled", Configured: true}
}

func (p *controlledProvider) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	select {
	case p.started <- query.FileName:
	default:
	}
	select {
	case <-p.block:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	parsed := metadata.ParseROMName(query.FileName)
	return []metadata.Candidate{{
		ProviderID: p.id, GameID: "g-" + parsed.Title, SystemID: query.SystemID, Title: parsed.Title,
	}}, nil
}

func (p *controlledProvider) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	return metadata.Metadata{ProviderID: p.id, ProviderGameID: candidate.GameID, Name: candidate.Title}, nil
}

type restartEnv struct {
	root     string
	dbPath   string
	cacheDir string
	dbStore  *database.Store
	manager  *tasks.Manager
	service  *Service
	repo     *store.Repository
}

func newRestartEnv(t *testing.T, prov provider.Provider) *restartEnv {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "restart.db")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	dbStore, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := media.NewCache(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	downloader, err := media.NewDownloader(media.DownloaderConfig{MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	manager := tasks.New(dbStore.DB(), tasks.Options{Workers: 1})
	repo := store.New(dbStore.DB())
	svc, err := New(Options{
		Repo: repo, Tasks: manager, Providers: provider.NewRegistry(prov),
		Downloader: downloader, Cache: cache,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	env := &restartEnv{root: root, dbPath: dbPath, cacheDir: cacheDir, dbStore: dbStore, manager: manager, service: svc, repo: repo}
	t.Cleanup(func() {
		manager.Stop()
		_ = dbStore.Close()
	})
	return env
}

func (e *restartEnv) reopen(t *testing.T, prov provider.Provider) *restartEnv {
	t.Helper()
	e.manager.Stop()
	if err := e.dbStore.Close(); err != nil {
		t.Fatal(err)
	}
	dbStore, err := database.Open(e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := media.NewCache(e.cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	downloader, err := media.NewDownloader(media.DownloaderConfig{MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	manager := tasks.New(dbStore.DB(), tasks.Options{Workers: 1})
	repo := store.New(dbStore.DB())
	svc, err := New(Options{
		Repo: repo, Tasks: manager, Providers: provider.NewRegistry(prov),
		Downloader: downloader, Cache: cache,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	reopened := &restartEnv{root: e.root, dbPath: e.dbPath, cacheDir: e.cacheDir, dbStore: dbStore, manager: manager, service: svc, repo: repo}
	t.Cleanup(func() {
		manager.Stop()
		_ = dbStore.Close()
	})
	return reopened
}

func TestCancelledScrapeLeavesConsistentLibraryAndRetrySucceeds(t *testing.T) {
	prov := newControlledProvider("controlled")
	env := newRestartEnv(t, prov)
	writeROMLibrary(t, env.root)
	if task, err := env.service.StartScan(context.Background(), env.root); err != nil {
		t.Fatal(err)
	} else if final := waitTask(t, env.manager, task.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("scan=%+v", final)
	}
	before, _, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})

	scrapeTask, err := env.service.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-prov.started:
	case <-time.After(2 * time.Second):
		t.Fatal("scrape did not start processing")
	}
	cancelled, err := env.service.CancelTask(context.Background(), scrapeTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, env.manager, scrapeTask.ID)
	if final.State != tasks.StateCancelled || cancelled.State == "" {
		t.Fatalf("cancelled task=%+v", final)
	}
	// No ROM was marked matched or lost, and no duplicates were created.
	roms, total, err := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	if err != nil || total != len(before) {
		t.Fatalf("ROM rows changed after cancel: total=%d err=%v", total, err)
	}
	for _, rom := range roms {
		if rom.MatchStatus == "auto" || rom.MatchStatus == "manual" {
			t.Fatalf("ROM marked matched despite cancelled scrape: %+v", rom)
		}
	}

	// Retry after release: the same task can be resubmitted and completes cleanly.
	prov.closeBlock()
	retryTask, err := env.service.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if retryTask.ID == scrapeTask.ID {
		t.Fatal("expected a new task for retry")
	}
	retryFinal := waitTask(t, env.manager, retryTask.ID)
	if retryFinal.State != tasks.StateSucceeded {
		t.Fatalf("retry task=%+v", retryFinal)
	}
	matched, total, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	if total != len(before) {
		t.Fatalf("duplicate ROM rows after retry: %d vs %d", total, len(before))
	}
	matchedCount := 0
	for _, rom := range matched {
		if rom.MatchStatus == "auto" {
			matchedCount++
		}
	}
	if matchedCount != 4 {
		t.Fatalf("expected all 4 ROMs matched after retry, got %d: %+v", matchedCount, matched)
	}
}

func TestGracefulShutdownMarksInterruptedAndRestartResumesWithoutDuplicates(t *testing.T) {
	prov := newControlledProvider("controlled")
	env := newRestartEnv(t, prov)
	writeROMLibrary(t, env.root)
	if task, err := env.service.StartScan(context.Background(), env.root); err != nil {
		t.Fatal(err)
	} else if final := waitTask(t, env.manager, task.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("scan=%+v", final)
	}
	before, _, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	idsBefore := map[string]int64{}
	for _, rom := range before {
		idsBefore[rom.SystemID+"/"+rom.Name] = rom.ID
	}

	scrapeTask, err := env.service.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-prov.started:
	case <-time.After(2 * time.Second):
		t.Fatal("scrape did not start processing")
	}
	// Simulate application shutdown while the task is running.
	env.manager.Stop()
	interrupted, err := env.manager.Get(context.Background(), scrapeTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if interrupted.State == tasks.StateSucceeded || (interrupted.State != tasks.StateInterrupted && interrupted.State != tasks.StateQueued && interrupted.State != tasks.StateRunning) {
		t.Fatalf("unexpected task state after shutdown: %s", interrupted.State)
	}
	if interrupted.State != tasks.StateInterrupted {
		t.Fatalf("shutdown must mark the running task interrupted, got %s", interrupted.State)
	}
	// Verify it did not record bogus success.
	var succeededItems int
	if err := env.dbStore.DB().QueryRow("SELECT COUNT(*) FROM task_items WHERE task_id = ? AND state = 'succeeded'", scrapeTask.ID).Scan(&succeededItems); err != nil {
		t.Fatal(err)
	}
	if succeededItems != 0 {
		t.Fatalf("cancelled-in-progress scrape recorded %d succeeded items", succeededItems)
	}

	// Restart from the same database; the interrupted task resumes and completes.
	prov.closeBlock()
	reopened := env.reopen(t, prov)
	// Reopen starts the manager and recovers the interrupted task automatically.
	final := waitTask(t, reopened.manager, scrapeTask.ID)
	if final.State != tasks.StateSucceeded {
		t.Fatalf("resumed task=%+v", final)
	}
	roms, total, err := reopened.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	if err != nil || total != len(before) {
		t.Fatalf("ROM rows duplicated after resume: total=%d err=%v", total, err)
	}
	for _, rom := range roms {
		if idsBefore[rom.SystemID+"/"+rom.Name] != rom.ID {
			t.Fatalf("ROM ID changed for %s: %d -> %d", rom.Name, idsBefore[rom.SystemID+"/"+rom.Name], rom.ID)
		}
		if rom.MatchStatus != "auto" {
			t.Fatalf("resumed scrape did not finish %s: %+v", rom.Name, rom)
		}
	}
}

type failingThenRecoveredProvider struct {
	provider.Provider
	fail bool
}

func (p *failingThenRecoveredProvider) Info() provider.Info {
	if p.fail {
		return provider.Info{ID: "flaky", Name: "Flaky", Configured: true}
	}
	info := p.Provider.Info()
	info.ID = "flaky"
	info.Name = "Flaky"
	return info
}

func (p *failingThenRecoveredProvider) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	if p.fail {
		return nil, provider.ErrQuotaExceeded
	}
	return p.Provider.Search(ctx, query)
}

func (p *failingThenRecoveredProvider) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	if p.fail {
		return metadata.Metadata{}, provider.ErrQuotaExceeded
	}
	return p.Provider.Fetch(ctx, candidate)
}

func TestFailedScrapeRetryDoesNotDuplicatePersistedRecords(t *testing.T) {
	base := mock.New("mock", "Mock", defaultCatalog("https://media.invalid"))
	prov := &failingThenRecoveredProvider{Provider: base, fail: true}
	env := newRestartEnv(t, prov)
	writeROMLibrary(t, env.root)
	if task, err := env.service.StartScan(context.Background(), env.root); err != nil {
		t.Fatal(err)
	} else if final := waitTask(t, env.manager, task.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("scan=%+v", final)
	}
	first, err := env.service.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	firstFinal := waitTask(t, env.manager, first.ID)
	if firstFinal.State != tasks.StateFailed || firstFinal.Error == "" {
		t.Fatalf("expected visible failure, got %+v", firstFinal)
	}
	before, total, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	if total != 4 {
		t.Fatalf("total=%d", total)
	}

	// Provider recovers; retrying produces no duplicate ROM or item rows.
	prov.fail = false
	second, err := env.service.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	secondFinal := waitTask(t, env.manager, second.ID)
	if secondFinal.State != tasks.StateSucceeded {
		t.Fatalf("retry=%+v", secondFinal)
	}
	after, totalAfter, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	if totalAfter != 4 || len(after) != 4 {
		t.Fatalf("duplicate ROMs after retry: total=%d", totalAfter)
	}
	idsBefore := map[int64]bool{}
	for _, rom := range before {
		idsBefore[rom.ID] = true
	}
	for _, rom := range after {
		if !idsBefore[rom.ID] {
			t.Fatalf("ROM ID %d changed on retry", rom.ID)
		}
	}
	autoCount := 0
	for _, rom := range after {
		if rom.MatchStatus == "auto" {
			autoCount++
		}
	}
	if autoCount != 2 {
		// DemoQuest and DemoQuest II are high-confidence; Twin Quest stays
		// ambiguous and Unmatched stays none.
		t.Fatalf("expected 2 auto matches, got %d", autoCount)
	}
}
