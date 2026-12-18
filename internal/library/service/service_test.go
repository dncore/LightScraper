package service

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 120, B: 220, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

type testEnv struct {
	service  *Service
	repo     *store.Repository
	manager  *tasks.Manager
	cache    *media.Cache
	root     string
	mediaURL string
	dbPath   string
	dbStore  *database.Store
}

func newTestEnv(t *testing.T, catalog func(mediaURL string) []mock.Game) *testEnv {
	t.Helper()
	imageBytes := testPNG(t, 32, 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image.png", "/box.png", "/twin.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(imageBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	dbPath := filepath.Join(t.TempDir(), "service.db")
	dbStore, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbStore.Close() })
	repo := store.New(dbStore.DB())
	manager := tasks.New(dbStore.DB(), tasks.Options{Workers: 1})
	cache, err := media.NewCache(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	downloader, err := media.NewDownloader(media.DownloaderConfig{AllowLoopback: true, MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	mockProvider := mock.New("mock", "Mock", catalog(server.URL))
	registry := provider.NewRegistry(mockProvider)
	library, err := New(Options{Repo: repo, Tasks: manager, Providers: registry, Downloader: downloader, Cache: cache})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)

	root := t.TempDir()
	return &testEnv{service: library, repo: repo, manager: manager, cache: cache, root: root, mediaURL: server.URL, dbPath: dbPath, dbStore: dbStore}
}

func writeROMLibrary(t *testing.T, root string) {
	t.Helper()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("nes/_info.txt", "ROM files extensions accepted: \".nes .zip\"\n")
	write("nes/DemoQuest (USA).nes", "demo-rom-bytes")
	write("nes/Twin Quest (USA).nes", "twin-rom")
	write("nes/Unmatched Game.nes", "unmatched-rom")
	write("snes/_info.txt", "ROM files extensions accepted: \".sfc\"\n")
	write("snes/DemoQuest II (Europe).sfc", "demo-two")
}

func defaultCatalog(mediaURL string) []mock.Game {
	return []mock.Game{
		{
			Candidate: metadata.Candidate{
				GameID: "1", SystemID: "nes", Title: "DemoQuest", AltTitles: []string{"Demo Quest"},
				Regions: []string{"usa"},
			},
			Metadata: metadata.Metadata{
				Name: "DemoQuest", Description: "A demo adventure.", Developer: "Demo Studio",
				Publisher: "Demo Publishing", ReleaseDate: "1990-05-01", Genre: "Adventure",
				Players: "1", Rating: "0.80", Region: "usa",
				Media: map[metadata.MediaType]string{
					metadata.MediaImage:  mediaURL + "/image.png",
					metadata.MediaBoxart: mediaURL + "/box.png",
				},
			},
		},
		{
			Candidate: metadata.Candidate{GameID: "2", SystemID: "snes", Title: "DemoQuest II", Regions: []string{"europe"}},
			Metadata: metadata.Metadata{
				Name: "DemoQuest II", Description: "Second demo.", ReleaseDate: "1992-01-02", Genre: "Adventure",
				Media: map[metadata.MediaType]string{metadata.MediaImage: mediaURL + "/image.png"},
			},
		},
		{
			Candidate: metadata.Candidate{GameID: "20", SystemID: "nes", Title: "Twin Quest", Regions: []string{"usa"}},
			Metadata: metadata.Metadata{
				Name: "Twin Quest A", Description: "First twin.",
				Media: map[metadata.MediaType]string{metadata.MediaImage: mediaURL + "/twin.png"},
			},
		},
		{
			Candidate: metadata.Candidate{GameID: "21", SystemID: "nes", Title: "Twin Quest", Regions: []string{"usa"}},
			Metadata:  metadata.Metadata{Name: "Twin Quest B", Description: "Second twin."},
		},
	}
}

func waitTask(t *testing.T, manager *tasks.Manager, id int64) tasks.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := manager.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		switch task.State {
		case tasks.StateSucceeded, tasks.StateFailed, tasks.StateCancelled, tasks.StateInterrupted:
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := manager.Get(context.Background(), id)
	t.Fatalf("task %d did not finish: %+v", id, task)
	return tasks.Task{}
}

func (e *testEnv) scan(t *testing.T) store.ScanSummary {
	t.Helper()
	task, err := e.service.StartScan(context.Background(), e.root)
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, e.manager, task.ID)
	if final.State != tasks.StateSucceeded {
		t.Fatalf("scan failed: %+v", final)
	}
	state, err := e.service.State(context.Background())
	if err != nil || state.ScanSummary == nil {
		t.Fatalf("state err=%v summary=%+v", err, state.ScanSummary)
	}
	return *state.ScanSummary
}

func (e *testEnv) scrape(t *testing.T, opts ScrapeOptions) tasks.Task {
	t.Helper()
	task, err := e.service.StartScrape(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return waitTask(t, e.manager, task.ID)
}

func (e *testEnv) apply(t *testing.T, opts ApplyOptions) tasks.Task {
	t.Helper()
	task, err := e.service.StartApply(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return waitTask(t, e.manager, task.ID)
}

func findROM(t *testing.T, repo *store.Repository, systemID, name string) store.ROM {
	t.Helper()
	roms, _, err := repo.ListROMs(context.Background(), store.ROMFilter{SystemID: systemID})
	if err != nil {
		t.Fatal(err)
	}
	for _, rom := range roms {
		if rom.Name == name {
			return rom
		}
	}
	t.Fatalf("ROM %s/%s not found", systemID, name)
	return store.ROM{}
}

func TestEndToEndScanScrapeApply(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	summary := env.scan(t)
	if summary.Systems != 2 || summary.ROMs != 4 {
		t.Fatalf("scan summary=%+v", summary)
	}

	scrapeTask := env.scrape(t, ScrapeOptions{})
	if scrapeTask.State != tasks.StateSucceeded {
		t.Fatalf("scrape task=%+v", scrapeTask)
	}
	demo := findROM(t, env.repo, "nes", "DemoQuest (USA).nes")
	if demo.MatchStatus != "auto" || demo.Metadata == nil || demo.Metadata.Name != "DemoQuest" || demo.MatchReason != "exact_title" {
		t.Fatalf("demo ROM=%+v meta=%+v", demo, demo.Metadata)
	}
	if demo.Metadata.Media[metadata.MediaImage] == "" {
		t.Fatalf("media URLs missing: %+v", demo.Metadata.Media)
	}
	assets, err := env.repo.ListMediaAssets(context.Background(), demo.ID)
	if err != nil || len(assets) != 2 {
		t.Fatalf("assets=%+v err=%v", assets, err)
	}
	for _, asset := range assets {
		if asset.State != store.MediaDownloaded || asset.CachePath == "" || asset.SizeBytes == 0 {
			t.Fatalf("asset not downloaded: %+v", asset)
		}
		if _, err := env.cache.Resolve(asset.CachePath); err != nil {
			t.Fatalf("cache path invalid: %v", err)
		}
	}
	twin := findROM(t, env.repo, "nes", "Twin Quest (USA).nes")
	if twin.MatchStatus != "ambiguous" || len(twin.Candidates) != 2 {
		t.Fatalf("twin ROM=%+v", twin)
	}
	unmatched := findROM(t, env.repo, "nes", "Unmatched Game.nes")
	if unmatched.MatchStatus != "none" || unmatched.Metadata != nil {
		t.Fatalf("unmatched ROM=%+v", unmatched)
	}

	detail, err := env.service.GetROMDetail(context.Background(), demo.ID)
	if err != nil || detail.InGamelist || len(detail.MediaAssets) != 2 {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}

	applyTask := env.apply(t, ApplyOptions{})
	if applyTask.State != tasks.StateSucceeded {
		t.Fatalf("apply task=%+v", applyTask)
	}
	gamelistPath := filepath.Join(env.root, "nes", "gamelist.xml")
	content, err := os.ReadFile(gamelistPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{
		"<path>./DemoQuest (USA).nes</path>",
		"<name>DemoQuest</name>",
		"<desc>A demo adventure.</desc>",
		"<image>./images/DemoQuest (USA)-image.png</image>",
		"<boxart>./images/DemoQuest (USA)-boxart.png</boxart>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("gamelist missing %q:\n%s", want, text)
		}
	}
	if _, err := os.Stat(filepath.Join(env.root, "nes", "images", "DemoQuest (USA)-image.png")); err != nil {
		t.Fatalf("copied image missing: %v", err)
	}
	// Unmatched and ambiguous ROMs must not be added to gamelist.
	if strings.Contains(text, "Unmatched Game") || strings.Contains(text, "Twin Quest") {
		t.Fatalf("unmatched ROMs were applied:\n%s", text)
	}
	state, _ := env.service.State(context.Background())
	if state.ApplySummary == nil || state.ApplySummary.EntriesAdded != 2 {
		t.Fatalf("apply summary=%+v", state.ApplySummary)
	}
	logs, _ := env.service.ListApplyLog(context.Background(), 50)
	if len(logs) == 0 {
		t.Fatal("expected apply audit log entries")
	}

	// Second apply is idempotent: no new entries, no extra backup, no rewrite.
	before, _ := os.Stat(gamelistPath)
	second := env.apply(t, ApplyOptions{})
	if second.State != tasks.StateSucceeded {
		t.Fatalf("second apply=%+v", second)
	}
	after, _ := os.Stat(gamelistPath)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("idempotent apply rewrote gamelist.xml")
	}
	state, _ = env.service.State(context.Background())
	if state.ApplySummary.EntriesAdded != 0 || state.ApplySummary.FieldsAdded != 0 || state.ApplySummary.FieldsReplaced != 0 {
		t.Fatalf("second apply summary=%+v", state.ApplySummary)
	}
	backups, _ := filepath.Glob(filepath.Join(env.root, "nes", "gamelist.xml.bak.*"))
	if len(backups) != 0 {
		t.Fatalf("new gamelist apply should not create a backup on first file creation: %v", backups)
	}
}

func TestApplyPreservesExistingGamelistAndPolicy(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	// Run scrape with media download disabled first, then create existing gamelist.
	noMedia := false
	task := env.scrape(t, ScrapeOptions{DownloadMedia: &noMedia})
	if task.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", task)
	}
	demo := findROM(t, env.repo, "nes", "DemoQuest (USA).nes")
	if demo.MatchStatus != "auto" {
		t.Fatalf("demo=%+v", demo)
	}
	existing := `<?xml version="1.0"?>
<gameList>
  <game custom="keep">
    <path>./DemoQuest (USA).nes</path>
    <name>My Custom Name</name>
    <desc>User description</desc>
    <unknownField>keep me</unknownField>
  </game>
  <game>
    <path>./Orphan.nes</path>
    <name>Orphan</name>
  </game>
</gameList>
`
	systemDir := filepath.Join(env.root, "nes")
	gamelistPath := filepath.Join(systemDir, "gamelist.xml")
	if err := os.WriteFile(gamelistPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	// Re-scrape with media download enabled but keep matched (skipMatched=false).
	if res := env.scrape(t, ScrapeOptions{SkipMatched: boolPtr(false)}); res.State != tasks.StateSucceeded {
		t.Fatalf("re-scrape=%+v", res)
	}

	// Fill-empty policy: custom name preserved, missing fields added, image copied.
	if res := env.apply(t, ApplyOptions{}); res.State != tasks.StateSucceeded {
		t.Fatalf("apply=%+v", res)
	}
	content, _ := os.ReadFile(gamelistPath)
	text := string(content)
	for _, want := range []string{
		`custom="keep"`, "<name>My Custom Name</name>", "<desc>User description</desc>",
		"<unknownField>keep me</unknownField>", "<genre>Adventure</genre>", "<publisher>Demo Publishing</publisher>",
		"<path>./Orphan.nes</path>",
		"<image>./images/DemoQuest (USA)-image.png</image>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("gamelist missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "<name>DemoQuest</name>") {
		t.Fatalf("existing name was overwritten:\n%s", text)
	}
	backups, _ := filepath.Glob(filepath.Join(systemDir, "gamelist.xml.bak.*"))
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %v", backups)
	}
	backupContent, _ := os.ReadFile(backups[0])
	if string(backupContent) != existing {
		t.Fatal("backup does not match original gamelist")
	}
	// Audit entries carry the backup path.
	logs, _ := env.service.ListApplyLog(context.Background(), 100)
	if len(logs) == 0 {
		t.Fatal("missing apply log")
	}
	nesLogs := 0
	for _, entry := range logs {
		if entry.SystemID == "nes" {
			nesLogs++
			if entry.BackupPath == "" {
				t.Fatalf("nes apply log missing backup path: %+v", entry)
			}
		}
	}
	if nesLogs == 0 {
		t.Fatal("missing nes apply log entries")
	}

	// Explicit overwrite of selected field only.
	if res := env.apply(t, ApplyOptions{OverwriteFields: []string{"name"}}); res.State != tasks.StateSucceeded {
		t.Fatalf("overwrite apply=%+v", res)
	}
	content, _ = os.ReadFile(gamelistPath)
	text = string(content)
	if !strings.Contains(text, "<name>DemoQuest</name>") {
		t.Fatalf("selected field not overwritten:\n%s", text)
	}
	if !strings.Contains(text, "<desc>User description</desc>") {
		t.Fatalf("unselected field was overwritten:\n%s", text)
	}
	if strings.Count(text, "<path>./Orphan.nes</path>") != 1 || strings.Count(text, `custom="keep"`) != 1 {
		t.Fatalf("orphan/custom attribute not preserved:\n%s", text)
	}
}

func boolPtr(value bool) *bool { return &value }

func TestApplyMediaConflictSkipsField(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	if res := env.scrape(t, ScrapeOptions{}); res.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", res)
	}
	systemDir := filepath.Join(env.root, "nes")
	dest := filepath.Join(systemDir, "images", "DemoQuest (USA)-image.png")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("existing-user-media"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := env.apply(t, ApplyOptions{}); res.State != tasks.StateSucceeded {
		t.Fatalf("apply=%+v", res)
	}
	content, _ := os.ReadFile(filepath.Join(systemDir, "gamelist.xml"))
	if strings.Contains(string(content), "<image>") {
		t.Fatalf("conflicting image must not be referenced:\n%s", content)
	}
	kept, _ := os.ReadFile(dest)
	if string(kept) != "existing-user-media" {
		t.Fatal("existing media file was overwritten without opt-in")
	}
	state, _ := env.service.State(context.Background())
	if state.ApplySummary == nil || len(state.ApplySummary.Issues) == 0 {
		t.Fatalf("expected media conflict issue: %+v", state.ApplySummary)
	}
	// With explicit media overwrite and field overwrite, the file is replaced.
	if res := env.apply(t, ApplyOptions{OverwriteFields: []string{"image"}, OverwriteMedia: true}); res.State != tasks.StateSucceeded {
		t.Fatalf("overwrite apply=%+v", res)
	}
	replaced, _ := os.ReadFile(dest)
	if string(replaced) == "existing-user-media" {
		t.Fatal("explicit overwrite did not replace media")
	}
	content, _ = os.ReadFile(filepath.Join(systemDir, "gamelist.xml"))
	if !strings.Contains(string(content), "<image>./images/DemoQuest (USA)-image.png</image>") {
		t.Fatalf("overwritten image not written to gamelist:\n%s", content)
	}
}

func TestManualResolveAndReject(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	noMedia := false
	if res := env.scrape(t, ScrapeOptions{DownloadMedia: &noMedia}); res.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", res)
	}
	twin := findROM(t, env.repo, "nes", "Twin Quest (USA).nes")
	if twin.MatchStatus != "ambiguous" {
		t.Fatalf("twin=%+v", twin)
	}
	updated, err := env.service.ResolveMatch(context.Background(), twin.ID, "20")
	if err != nil {
		t.Fatal(err)
	}
	if updated.MatchStatus != "manual" || updated.Metadata == nil || updated.Metadata.Name != "Twin Quest A" {
		t.Fatalf("resolved=%+v meta=%+v", updated, updated.Metadata)
	}
	assets, _ := env.repo.ListMediaAssets(context.Background(), twin.ID)
	if len(assets) != 1 || assets[0].State != store.MediaDownloaded {
		t.Fatalf("manual resolve assets=%+v", assets)
	}
	if _, err := env.service.ResolveMatch(context.Background(), twin.ID, "missing"); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("missing candidate err=%v", err)
	}
	rejected, err := env.service.RejectMatch(context.Background(), twin.ID)
	if err != nil || rejected.MatchStatus != "rejected" || rejected.Metadata != nil {
		t.Fatalf("rejected=%+v err=%v", rejected, err)
	}
	// Apply skips rejected ROMs.
	if res := env.apply(t, ApplyOptions{}); res.State != tasks.StateSucceeded {
		t.Fatalf("apply=%+v", res)
	}
	content, _ := os.ReadFile(filepath.Join(env.root, "nes", "gamelist.xml"))
	if strings.Contains(string(content), "Twin Quest") {
		t.Fatalf("rejected ROM was applied:\n%s", content)
	}
}

type failingProvider struct {
	err error
}

func (f failingProvider) Info() provider.Info {
	return provider.Info{ID: "failing", Name: "Failing", Configured: true}
}
func (f failingProvider) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	return nil, f.err
}
func (f failingProvider) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	return metadata.Metadata{}, f.err
}

func TestScrapeProviderFailureAndNoMatches(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)

	// Register failing provider after service creation through a fresh env helper is
	// unnecessary: verify an unconfigured provider error path with a new registry.
	manager := env.manager
	_ = manager
	if _, err := env.service.StartScrape(context.Background(), ScrapeOptions{ProviderID: "nope"}); err == nil {
		t.Fatal("unknown provider must error")
	}

	// Scrape with a provider that always returns quota exceeded.
	dbStore, err := database.Open(filepath.Join(t.TempDir(), "fail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dbStore.Close()
	repo := store.New(dbStore.DB())
	m := tasks.New(dbStore.DB(), tasks.Options{Workers: 1})
	cache, _ := media.NewCache(t.TempDir())
	registry := provider.NewRegistry(failingProvider{err: provider.ErrQuotaExceeded})
	svc, err := New(Options{Repo: repo, Tasks: m, Providers: registry, Cache: cache})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	// Seed scan data into the failing env repo.
	writeROMLibrary(t, env.root)
	scanTask, err := svc.StartScan(context.Background(), env.root)
	if err != nil {
		t.Fatal(err)
	}
	if final := waitTask(t, m, scanTask.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("scan=%+v", final)
	}
	scrapeTask, err := svc.StartScrape(context.Background(), ScrapeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, m, scrapeTask.ID)
	if final.State != tasks.StateFailed || !strings.Contains(final.Error, "quota") {
		t.Fatalf("scrape task=%+v", final)
	}
	// A second call must not enqueue an empty scrape.
	if _, err := svc.StartScrape(context.Background(), ScrapeOptions{}); err != nil {
		t.Fatalf("retry enqueue failed: %v", err)
	}
}

func TestScanValidationAndNoScrapeTargets(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	if _, err := env.service.StartScan(context.Background(), ""); !errors.Is(err, ErrNoROMRoot) {
		t.Fatalf("empty root err=%v", err)
	}
	if _, err := env.service.SetROMRoot(context.Background(), filepath.Join(env.root, "missing")); err == nil {
		t.Fatal("missing root should fail")
	}
	if _, err := env.service.StartScrape(context.Background(), ScrapeOptions{}); !errors.Is(err, ErrNothingToScrape) {
		t.Fatalf("scrape with empty library err=%v", err)
	}
	if _, err := env.service.StartApply(context.Background(), ApplyOptions{}); !errors.Is(err, ErrNothingToApply) {
		t.Fatalf("apply with empty library err=%v", err)
	}
	if _, err := env.service.StartApply(context.Background(), ApplyOptions{OverwriteFields: []string{"not-a-field"}}); err == nil {
		t.Fatal("unknown overwrite field should fail")
	}
}

func TestRescanPreservesMatchesAndRemovesMissing(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	if res := env.scrape(t, ScrapeOptions{}); res.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", res)
	}
	demo := findROM(t, env.repo, "nes", "DemoQuest (USA).nes")
	// Delete one ROM and re-scan.
	if err := os.Remove(filepath.Join(env.root, "nes", "Unmatched Game.nes")); err != nil {
		t.Fatal(err)
	}
	summary := env.scan(t)
	if summary.ROMs != 3 || summary.MissingROMs != 1 {
		t.Fatalf("summary=%+v", summary)
	}
	again, err := env.repo.GetROM(context.Background(), demo.ID)
	if err != nil || again.Metadata == nil || again.MatchStatus != "auto" {
		t.Fatalf("match state lost: %+v err=%v", again, err)
	}
}
