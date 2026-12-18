package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/gamelist"
	"github.com/dncore/lightscraper/internal/library/scanner"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/provider/mock"
	"github.com/dncore/lightscraper/internal/tasks"
)

type fileSnapshot struct {
	sha256  string
	mode    os.FileMode
	modTime time.Time
	size    int64
}

func snapshotFiles(t *testing.T, root string) map[string]fileSnapshot {
	t.Helper()
	snapshots := map[string]fileSnapshot{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		snapshots[filepath.ToSlash(rel)] = fileSnapshot{
			sha256: hex.EncodeToString(sum[:]), mode: info.Mode(), modTime: info.ModTime(), size: info.Size(),
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot files: %v", err)
	}
	return snapshots
}

// TestEndToEndMVPAcceptance is the Phase C deterministic acceptance scenario:
// scan → mock scrape (auto + manual review) → media download → non-destructive
// apply → shutdown/restart → rescan → repeated apply → ROM immutability.
func TestEndToEndMVPAcceptance(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)

	// Pre-existing user gamelist with custom values, an unknown field/attribute
	// and an unrelated entry that must all survive.
	nesDir := filepath.Join(env.root, "nes")
	gamelistPath := filepath.Join(nesDir, "gamelist.xml")
	originalGamelist := `<?xml version="1.0" encoding="UTF-8"?>
<gameList>
  <game customAttr="keep">
    <path>./DemoQuest (USA).nes</path>
    <name>User Custom Name</name>
    <desc>User description</desc>
    <unknownField>keep me</unknownField>
  </game>
  <game>
    <path>./Orphan (USA).nes</path>
    <name>Orphan</name>
  </game>
</gameList>
`
	if err := os.WriteFile(gamelistPath, []byte(originalGamelist), 0o644); err != nil {
		t.Fatal(err)
	}

	// Snapshot the whole root before work (includes gamelist user file).
	beforeAll := snapshotFiles(t, env.root)

	// 1–2. Scan clean library.
	summary := env.scan(t)
	if summary.Systems != 2 || summary.ROMs != 4 || summary.MissingROMs != 0 {
		t.Fatalf("initial scan summary=%+v", summary)
	}
	snes1 := findROM(t, env.repo, "snes", "DemoQuest II (Europe).sfc")

	// 3–4. Scrape with mock provider; auto match + manual review decision.
	scrapeTask := env.scrape(t, ScrapeOptions{})
	if scrapeTask.State != tasks.StateSucceeded {
		t.Fatalf("scrape task=%+v", scrapeTask)
	}
	demo := findROM(t, env.repo, "nes", "DemoQuest (USA).nes")
	if demo.MatchStatus != "auto" || demo.Metadata == nil || demo.Metadata.Name != "DemoQuest" {
		t.Fatalf("auto match not persisted: %+v", demo)
	}
	twin := findROM(t, env.repo, "nes", "Twin Quest (USA).nes")
	if twin.MatchStatus != "ambiguous" || len(twin.Candidates) != 2 {
		t.Fatalf("ambiguous candidate state wrong: %+v", twin)
	}
	resolved, err := env.service.ResolveMatch(context.Background(), twin.ID, "20")
	if err != nil || resolved.MatchStatus != "manual" || resolved.Metadata == nil || resolved.Metadata.Name != "Twin Quest A" {
		t.Fatalf("manual resolve failed: %+v err=%v", resolved, err)
	}
	if got := findROM(t, env.repo, "nes", "Unmatched Game.nes").MatchStatus; got != "none" {
		t.Fatalf("unmatched status=%q", got)
	}
	// 5. Media downloaded from local test server into cache.
	assets, err := env.repo.ListMediaAssets(context.Background(), demo.ID)
	if err != nil || len(assets) != 2 {
		t.Fatalf("demo media assets=%+v err=%v", assets, err)
	}
	for _, asset := range assets {
		if asset.State != store.MediaDownloaded || asset.CachePath == "" {
			t.Fatalf("asset not downloaded: %+v", asset)
		}
		if _, err := env.cache.Read(asset.CachePath); err != nil {
			t.Fatalf("cache entry unreadable: %v", err)
		}
	}

	// 6. Apply approved metadata and media.
	applyTask := env.apply(t, ApplyOptions{})
	if applyTask.State != tasks.StateSucceeded {
		t.Fatalf("apply task=%+v", applyTask)
	}
	content, err := os.ReadFile(gamelistPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, want := range []string{
		`customAttr="keep"`, "<name>User Custom Name</name>", "<desc>User description</desc>",
		"<unknownField>keep me</unknownField>", "<path>./Orphan (USA).nes</path>",
		"<genre>Adventure</genre>", "<publisher>Demo Publishing</publisher>",
		"<image>./images/DemoQuest (USA)-image.png</image>",
		"<path>./Twin Quest (USA).nes</path>", "<name>Twin Quest A</name>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("gamelist missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "<name>DemoQuest</name>") || strings.Contains(text, "Unmatched Game") {
		t.Fatalf("user data overwritten or unmatched ROM applied:\n%s", text)
	}
	backups, _ := filepath.Glob(filepath.Join(nesDir, "gamelist.xml.bak.*"))
	if len(backups) != 1 {
		t.Fatalf("expected one backup after first apply, got %v", backups)
	}
	backupBytes, _ := os.ReadFile(backups[0])
	if string(backupBytes) != originalGamelist {
		t.Fatal("backup does not match the pre-apply gamelist")
	}
	// Media copied next to the gamelist and referenced by relative path.
	copiedImage := filepath.Join(nesDir, "images", "DemoQuest (USA)-image.png")
	if _, err := os.Stat(copiedImage); err != nil {
		t.Fatalf("copied media missing: %v", err)
	}
	parsed, err := gamelist.Parse(nesDir, content)
	if err != nil {
		t.Fatalf("reparse gamelist: %v", err)
	}
	seenPaths := map[string]int{}
	for _, entry := range parsed.Entries {
		seenPaths[entry.Path.Raw]++
	}
	if seenPaths["./DemoQuest (USA).nes"] != 1 || seenPaths["./Twin Quest (USA).nes"] != 1 || seenPaths["./Orphan (USA).nes"] != 1 {
		t.Fatalf("unexpected gamelist entry paths: %v", seenPaths)
	}
	snesGamelistBytes, err := os.ReadFile(filepath.Join(env.root, "snes", "gamelist.xml"))
	if err != nil {
		t.Fatalf("snes gamelist not created: %v", err)
	}
	if !strings.Contains(string(snesGamelistBytes), "<path>./DemoQuest II (Europe).sfc</path>") || !strings.Contains(string(snesGamelistBytes), "<name>DemoQuest II</name>") {
		t.Fatalf("snes gamelist content unexpected:\n%s", snesGamelistBytes)
	}

	// Record state before simulated application restart.
	idsBefore := map[string]int64{"demo": demo.ID, "twin": twin.ID, "snes": snes1.ID}
	time.Sleep(10 * time.Millisecond)
	beforeSecondRun := snapshotFiles(t, env.root)
	backupsBefore := len(backups)

	// 7. Shut down worker + database and reopen from disk.
	env.manager.Stop()
	if err := env.dbStore.Close(); err != nil {
		t.Fatal(err)
	}

	dbStore2, err := database.Open(env.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo2 := store.New(dbStore2.DB())
	manager2 := tasks.New(dbStore2.DB(), tasks.Options{Workers: 1})
	cache2, err := media.NewCache(env.cache.Root())
	if err != nil {
		t.Fatal(err)
	}
	downloader2, err := media.NewDownloader(media.DownloaderConfig{AllowLoopback: true, MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	mock2 := mock.New("mock", "Mock", defaultCatalog(env.mediaURL))
	service2, err := New(Options{
		Repo: repo2, Tasks: manager2, Providers: provider.NewRegistry(mock2),
		Downloader: downloader2, Cache: cache2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager2.Stop()
	defer dbStore2.Close()

	// After restart: stable IDs and persisted match/media state.
	for label, id := range idsBefore {
		rom, err := repo2.GetROM(context.Background(), id)
		if err != nil || !rom.Present {
			t.Fatalf("rom %s lost after restart: %+v err=%v", label, rom, err)
		}
	}
	afterRestart := findROM(t, repo2, "nes", "Twin Quest (USA).nes")
	if afterRestart.MatchStatus != "manual" || afterRestart.Metadata == nil || afterRestart.Metadata.Name != "Twin Quest A" {
		t.Fatalf("manual match lost after restart: %+v", afterRestart)
	}
	if assets, _ := repo2.ListMediaAssets(context.Background(), idsBefore["demo"]); len(assets) != 2 {
		t.Fatalf("media assets lost after restart: %+v", assets)
	}

	// 8. Rescan from the restarted service: stable IDs, no duplicates, preserved state.
	scanTask2, err := service2.StartScan(context.Background(), env.root)
	if err != nil {
		t.Fatal(err)
	}
	if final := waitTask(t, manager2, scanTask2.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("rescan after restart=%+v", final)
	}
	allROMs, total, err := repo2.ListROMs(context.Background(), store.ROMFilter{Limit: 500})
	if err != nil || total != 4 || len(allROMs) != 4 {
		t.Fatalf("duplicate or lost ROMs after rescan: total=%d err=%v", total, err)
	}
	idsAfter := map[string]int64{}
	for _, rom := range allROMs {
		idsAfter[rom.SystemID+"/"+rom.Name] = rom.ID
	}
	if idsAfter["nes/DemoQuest (USA).nes"] != idsBefore["demo"] || idsAfter["nes/Twin Quest (USA).nes"] != idsBefore["twin"] || idsAfter["snes/DemoQuest II (Europe).sfc"] != idsBefore["snes"] {
		t.Fatalf("ROM IDs changed across rescan: before=%v after=%v", idsBefore, idsAfter)
	}
	snesAfter := findROM(t, repo2, "snes", "DemoQuest II (Europe).sfc")
	if snesAfter.MatchStatus != "auto" || snesAfter.Metadata == nil {
		t.Fatalf("snes match lost after rescan: %+v", snesAfter)
	}
	contentAfterRescan, _ := os.ReadFile(gamelistPath)
	if !bytes.Equal(contentAfterRescan, content) {
		t.Fatal("rescan modified gamelist.xml")
	}

	// 9. Repeat apply: idempotent (no write, no backup, no duplicate entries).
	applyTask2, err := service2.StartApply(context.Background(), ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	finalApply := waitTask(t, manager2, applyTask2.ID)
	if finalApply.State != tasks.StateSucceeded {
		t.Fatalf("repeat apply=%+v", finalApply)
	}
	state2, err := service2.State(context.Background())
	if err != nil || state2.ApplySummary == nil {
		t.Fatalf("state after repeat apply err=%v", err)
	}
	if state2.ApplySummary.EntriesAdded != 0 || state2.ApplySummary.FieldsAdded != 0 || state2.ApplySummary.FieldsReplaced != 0 || state2.ApplySummary.MediaCopied != 0 {
		t.Fatalf("repeat apply was not idempotent: %+v", state2.ApplySummary)
	}
	contentAfterSecond, _ := os.ReadFile(gamelistPath)
	if !bytes.Equal(contentAfterSecond, content) {
		t.Fatal("repeat apply changed gamelist bytes")
	}
	backupsAfter, _ := filepath.Glob(filepath.Join(nesDir, "gamelist.xml.bak.*"))
	if len(backupsAfter) != backupsBefore {
		t.Fatalf("repeat apply created a new backup: before=%d after=%d", backupsBefore, len(backupsAfter))
	}
	afterSecondRun := snapshotFiles(t, env.root)
	if afterSecondRun["nes/gamelist.xml"] != beforeSecondRun["nes/gamelist.xml"] {
		t.Fatal("repeat apply rewrote the existing gamelist.xml or its metadata")
	}
	if afterSecondRun["snes/gamelist.xml"] != beforeSecondRun["snes/gamelist.xml"] {
		t.Fatal("repeat apply rewrote the created gamelist.xml or its metadata")
	}

	// 10. Synthetic ROM files and Batocera config files remain untouched.
	afterAll := snapshotFiles(t, env.root)
	for rel, before := range beforeAll {
		if rel == "nes/gamelist.xml" || strings.HasPrefix(rel, "nes/images/") || strings.HasPrefix(rel, "snes/images/") || strings.HasPrefix(filepath.ToSlash(rel), "nes/videos/") || strings.HasPrefix(filepath.ToSlash(rel), "snes/videos/") {
			continue
		}
		after, exists := afterAll[rel]
		if !exists {
			t.Fatalf("file %s disappeared", rel)
		}
		if rel == "nes/gamelist.xml" {
			continue
		}
		if rel == "snes/gamelist.xml" {
			continue
		}
		if before.sha256 != after.sha256 || before.size != after.size || before.mode != after.mode || !before.modTime.Equal(after.modTime) {
			t.Fatalf("ROM/config/media file %s was modified: before=%+v after=%+v", rel, before, after)
		}
	}
}

// TestApplyCorruptGamelistDoesNotOverwriteOrBlockOtherSystems verifies invalid
// XML in one system is reported and untouched while another system still applies.
func TestApplyCorruptGamelistDoesNotOverwriteOrBlockOtherSystems(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	if task := env.scrape(t, ScrapeOptions{}); task.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", task)
	}
	nesDir := filepath.Join(env.root, "nes")
	corrupt := "<gameList><game><path>./DemoQuest (USA).nes</path>"
	corruptPath := filepath.Join(nesDir, "gamelist.xml")
	if err := os.WriteFile(corruptPath, []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(corruptPath)

	task := env.apply(t, ApplyOptions{})
	if task.State != tasks.StateSucceeded {
		t.Fatalf("apply should succeed partially: %+v", task)
	}
	afterBytes, _ := os.ReadFile(corruptPath)
	if string(afterBytes) != corrupt {
		t.Fatal("corrupt gamelist was modified")
	}
	after, _ := os.Stat(corruptPath)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("corrupt gamelist mtime changed")
	}
	backups, _ := filepath.Glob(filepath.Join(nesDir, "gamelist.xml.bak.*"))
	if len(backups) != 0 {
		t.Fatalf("no backup should be created for a failed load: %v", backups)
	}
	state, _ := env.service.State(context.Background())
	if state.ApplySummary == nil || state.ApplySummary.SystemsFailed != 1 || state.ApplySummary.SystemsProcessed != 1 {
		t.Fatalf("apply summary=%+v", state.ApplySummary)
	}
	if len(state.ApplySummary.Issues) == 0 || !strings.Contains(state.ApplySummary.Issues[0], "nes") {
		t.Fatalf("missing system issue: %+v", state.ApplySummary.Issues)
	}
	// The healthy snes system still received its gamelist.
	if _, err := os.Stat(filepath.Join(env.root, "snes", "gamelist.xml")); err != nil {
		t.Fatalf("snes gamelist missing: %v", err)
	}
}

// TestRescanHandlesChangesAndPartialSystemFailures exercises additions,
// renames, content changes, removals and partially failing system directories.
func TestRescanHandlesChangesAndPartialSystemFailures(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	if task := env.scrape(t, ScrapeOptions{}); task.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", task)
	}
	demo := findROM(t, env.repo, "nes", "DemoQuest (USA).nes")
	unchanged := findROM(t, env.repo, "nes", "Twin Quest (USA).nes")

	// Add a ROM, rename one (old disappears, new is separate), delete one,
	// change the content of one, and break a system's _info.txt.
	nesDir := filepath.Join(env.root, "nes")
	if err := os.WriteFile(filepath.Join(nesDir, "New Game (USA).nes"), []byte("new-rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(nesDir, "Unmatched Game.nes"), filepath.Join(nesDir, "Renamed Game (USA).nes")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(nesDir, "Twin Quest (USA).nes")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nesDir, "DemoQuest (USA).nes"), []byte("changed-rom-content-longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.root, "snes", "_info.txt"), []byte("no extension list here\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary := env.scan(t)
	if summary.Systems != 2 || summary.MissingROMs == 0 {
		t.Fatalf("rescan summary=%+v", summary)
	}
	// Unchanged-path ROMs keep IDs and match state, even when metadata changed.
	demoAgain, err := env.repo.GetROM(context.Background(), demo.ID)
	if err != nil || !demoAgain.Present || demoAgain.MatchStatus != "auto" || demoAgain.MatchStatus == "" {
		t.Fatalf("demo after rescan=%+v err=%v", demoAgain, err)
	}
	if demoAgain.SizeBytes == demo.SizeBytes {
		t.Fatalf("changed file size not refreshed: %d", demoAgain.SizeBytes)
	}
	if _, err := env.repo.GetROM(context.Background(), unchanged.ID); err != nil {
		t.Fatalf("removed ROM history lost: %v", err)
	}
	missing, total, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{SystemID: "nes", IncludeMissing: true})
	if total != 5 {
		t.Fatalf("expected 5 total nes rows (3 original + 1 added + 1 renamed), got %d: %+v", total, missing)
	}
	presentCount := 0
	var presentNames []string
	for _, rom := range missing {
		if rom.Present {
			presentCount++
			presentNames = append(presentNames, rom.Name)
		}
	}
	sort.Strings(presentNames)
	if presentCount != 3 {
		t.Fatalf("present nes ROMs=%d names=%v", presentCount, presentNames)
	}
	// snes directory lost its valid _info.txt: system still exists with issue.
	state, _ := env.service.State(context.Background())
	if state.ScanSummary == nil || state.ScanSummary.Systems != 2 {
		t.Fatalf("scan summary=%+v", state.ScanSummary)
	}
	foundIssue := false
	for _, issue := range state.ScanIssues {
		if issue.SystemID == "snes" && issue.Kind == scanner.IssueInfoInvalid {
			foundIssue = true
		}
	}
	if !foundIssue {
		t.Fatalf("expected info_invalid issue for snes, got %+v", state.ScanIssues)
	}
}

// TestServiceScanIsReadOnly verifies the service-level scan does not alter ROM
// or Batocera configuration files.
func TestServiceScanIsReadOnly(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	before := snapshotFiles(t, env.root)
	env.scan(t)
	after := snapshotFiles(t, env.root)
	if len(before) != len(after) {
		t.Fatalf("file count changed: %d -> %d", len(before), len(after))
	}
	for rel, want := range before {
		got, ok := after[rel]
		if !ok || got != want {
			t.Fatalf("scan modified %s: before=%+v after=%+v", rel, want, got)
		}
	}
}

// TestMetadataDoesNotOverwriteExistingValues verifies policy through the full
// service path for a field added by the user plus an unknown field.
func TestMetadataDoesNotOverwriteExistingValues(t *testing.T) {
	env := newTestEnv(t, defaultCatalog)
	writeROMLibrary(t, env.root)
	env.scan(t)
	if task := env.scrape(t, ScrapeOptions{}); task.State != tasks.StateSucceeded {
		t.Fatalf("scrape=%+v", task)
	}
	systemDir := filepath.Join(env.root, "nes")
	gamelistPath := filepath.Join(systemDir, "gamelist.xml")
	initial := `<gameList>
  <game>
    <path>./DemoQuest (USA).nes</path>
    <name>Mine</name>
    <genre>My Genre</genre>
    <extraUserNode>keep</extraUserNode>
  </game>
</gameList>
`
	if err := os.WriteFile(gamelistPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if task := env.apply(t, ApplyOptions{}); task.State != tasks.StateSucceeded {
		t.Fatalf("apply=%+v", task)
	}
	content, _ := os.ReadFile(gamelistPath)
	text := string(content)
	if !strings.Contains(text, "<name>Mine</name>") || !strings.Contains(text, "<genre>My Genre</genre>") || !strings.Contains(text, "<extraUserNode>keep</extraUserNode>") {
		t.Fatalf("existing user values were overwritten:\n%s", text)
	}
	if !strings.Contains(text, "<publisher>Demo Publishing</publisher>") {
		t.Fatalf("empty field was not filled:\n%s", text)
	}
}
