package health

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/scanner"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
)

type healthEnv struct {
	repo  *store.Repository
	cache *media.Cache
	root  string
}

func newHealthEnv(t *testing.T) *healthEnv {
	t.Helper()
	dbStore, err := database.Open(filepath.Join(t.TempDir(), "health.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbStore.Close() })
	cache, err := media.NewCache(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	return &healthEnv{repo: store.New(dbStore.DB()), cache: cache, root: t.TempDir()}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scanResult(root string, systems []scanner.SystemResult) scanner.ScanResult {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	return scanner.ScanResult{Root: root, FinishedAt: now, Systems: systems}
}

func system(id, path string, roms ...string) scanner.SystemResult {
	result := scanner.SystemResult{ID: id, Path: path, Extensions: []string{".nes"}}
	for _, rom := range roms {
		result.ROMs = append(result.ROMs, scanner.ROMEntry{
			SystemID: id, Name: filepath.Base(rom), RelativePath: rom, Extension: filepath.Ext(rom),
			AbsolutePath: filepath.Join(path, filepath.FromSlash(rom)), SizeBytes: 10,
			ModTime: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), DisplayName: rom,
		})
	}
	result.ROMCount = len(result.ROMs)
	return result
}

func pngDownload(t *testing.T, colorValue color.RGBA) media.Download {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, colorValue)
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return media.NewDownload(buffer.Bytes(), "image/png", "png", 4, 4)
}

func codesBySeverity(report Report) []string {
	var codes []string
	for _, issue := range report.Issues {
		codes = append(codes, issue.Code)
	}
	return codes
}

func containsCode(report Report, code string) bool {
	for _, issue := range report.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestAnalyzeHealthyLibrary(t *testing.T) {
	env := newHealthEnv(t)
	systemDir := filepath.Join(env.root, "nes")
	writeFile(t, filepath.Join(systemDir, "A.nes"), "rom")
	writeFile(t, filepath.Join(systemDir, "images", "A-image.png"), "image")
	writeFile(t, filepath.Join(systemDir, "gamelist.xml"), `<gameList>
  <game>
    <path>./A.nes</path>
    <name>A</name>
    <image>./images/A-image.png</image>
  </game>
</gameList>
`)
	_, err := env.repo.ReplaceScan(context.Background(), scanResult(env.root, []scanner.SystemResult{system("nes", systemDir, "A.nes")}))
	if err != nil {
		t.Fatal(err)
	}
	roms, _, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{})
	stored, _ := env.cache.Put("nes", metadata.MediaImage, pngDownload(t, color.RGBA{R: 255, A: 255}))
	if err := env.repo.UpdateROMMatch(context.Background(), roms[0].ID, store.ROMMatchUpdate{
		Metadata: &metadata.Metadata{Name: "A"}, MatchStatus: "auto", MatchScore: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.repo.UpsertMediaAsset(context.Background(), store.MediaAsset{
		ROMID: roms[0].ID, MediaType: "image", CachePath: stored.RelativePath, State: store.MediaDownloaded,
	}); err != nil {
		t.Fatal(err)
	}
	report, err := Analyze(context.Background(), Options{Repo: env.repo, Cache: env.cache})
	if err != nil {
		t.Fatal(err)
	}
	if report.TotalIssues != 0 || len(report.Issues) != 0 {
		t.Fatalf("healthy library produced issues: %+v", report.Issues)
	}
	if report.Systems != 1 || report.ROMs != 1 || report.Counts["error"] != 0 {
		t.Fatalf("report=%+v", report)
	}
}

func TestAnalyzeDetectsLibraryProblems(t *testing.T) {
	env := newHealthEnv(t)
	nesDir := filepath.Join(env.root, "nes")
	writeFile(t, filepath.Join(nesDir, "A.nes"), "a")
	writeFile(t, filepath.Join(nesDir, "B.nes"), "b")
	writeFile(t, filepath.Join(nesDir, "C.nes"), "c")
	// Missing.nes is recorded by the scan but intentionally absent on disk.
	writeFile(t, filepath.Join(nesDir, "gamelist.xml"), `<?xml version="1.0"?>
<gameList>
  <game>
    <path>./A.nes</path>
    <name>A</name>
    <image>./images/missing.png</image>
  </game>
  <game>
    <path>./A.nes</path>
    <name>A duplicate</name>
  </game>
  <game>
    <path>./Ghost.nes</path>
    <name>Ghost</name>
  </game>
  <game>
    <path>../outside.nes</path>
    <name>Outside</name>
  </game>
  <game>
    <path>./B.nes</path>
    <name>B</name>
    <image>./../evil.png</image>
  </game>
</gameList>
`)
	gbDir := filepath.Join(env.root, "gb")
	if err := os.MkdirAll(gbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	snesDir := filepath.Join(env.root, "snes")   // not created
	ggDir := filepath.Join(env.root, "gamegear") // not created; removed in the second scan

	systems := []scanner.SystemResult{
		system("nes", nesDir, "A.nes", "B.nes", "C.nes", "Missing.nes"),
		system("gb", gbDir),
		system("snes", snesDir, "S.sfc"),
		system("gamegear", ggDir, "G.gg"),
	}
	summary, err := env.repo.ReplaceScan(context.Background(), scanResult(env.root, systems))
	if err != nil {
		t.Fatal(err)
	}
	if summary.Systems != 4 {
		t.Fatalf("summary=%+v", summary)
	}
	// The snes directory is missing on disk even though it is still present in
	// the stored scan; gamegear disappears from the library entirely.
	if _, err := env.repo.ReplaceScan(context.Background(), scanResult(env.root, systems[:3])); err != nil {
		t.Fatal(err)
	}
	roms, _, _ := env.repo.ListROMs(context.Background(), store.ROMFilter{SystemID: "nes"})
	byName := map[string]store.ROM{}
	for _, rom := range roms {
		byName[rom.Name] = rom
	}
	if err := env.repo.UpdateROMMatch(context.Background(), byName["A.nes"].ID, store.ROMMatchUpdate{Metadata: &metadata.Metadata{Name: "A"}, MatchStatus: "auto"}); err != nil {
		t.Fatal(err)
	}
	if err := env.repo.UpdateROMMatch(context.Background(), byName["B.nes"].ID, store.ROMMatchUpdate{MatchStatus: "ambiguous", MatchScore: 0.8}); err != nil {
		t.Fatal(err)
	}
	if err := env.repo.SetROMError(context.Background(), byName["C.nes"].ID, "network timeout"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.repo.UpsertMediaAsset(context.Background(), store.MediaAsset{ROMID: byName["A.nes"].ID, MediaType: "image", State: store.MediaFailed, Error: "HTTP 404"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.repo.UpsertMediaAsset(context.Background(), store.MediaAsset{ROMID: byName["B.nes"].ID, MediaType: "boxart", CachePath: "nes/ab/missing.png", State: store.MediaDownloaded}); err != nil {
		t.Fatal(err)
	}

	report, err := Analyze(context.Background(), Options{Repo: env.repo, Cache: env.cache})
	if err != nil {
		t.Fatal(err)
	}
	wantCodes := []string{
		"system_missing",
		"gamelist_media_missing", "gamelist_duplicate_path", "gamelist_orphan_entry", "gamelist_path_unsafe", "gamelist_media_outside",
		"rom_missing_on_disk", "match_error", "match_ambiguous", "media_failed", "media_cache_missing",
		"gamelist_missing", "metadata_missing", "rom_not_in_gamelist", "system_removed",
	}
	for _, code := range wantCodes {
		if !containsCode(report, code) {
			t.Errorf("missing health code %q; got %v", code, codesBySeverity(report))
		}
	}
	if report.Counts["error"] == 0 || report.Counts["warning"] == 0 || report.Counts["info"] == 0 {
		t.Fatalf("counts=%v", report.Counts)
	}
	// Severe issues sort before warnings and info.
	rank := map[Severity]int{SeverityError: 0, SeverityWarning: 1, SeverityInfo: 2}
	for i := 1; i < len(report.Issues); i++ {
		if rank[report.Issues[i-1].Severity] > rank[report.Issues[i].Severity] {
			t.Fatalf("issues not sorted by severity: %v", codesBySeverity(report))
		}
	}

	// Truncation keeps total counts accurate.
	truncated, err := Analyze(context.Background(), Options{Repo: env.repo, Cache: env.cache, MaxIssues: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !truncated.Truncated || len(truncated.Issues) != 3 || truncated.TotalIssues != report.TotalIssues {
		t.Fatalf("truncated=%+v", truncated)
	}
}

func TestAnalyzeGamelistErrorsAndSymlink(t *testing.T) {
	env := newHealthEnv(t)
	invalidDir := filepath.Join(env.root, "nes")
	writeFile(t, filepath.Join(invalidDir, "gamelist.xml"), "<gameList><game>")
	emptyDir := filepath.Join(env.root, "snes")
	writeFile(t, filepath.Join(emptyDir, "gamelist.xml"), "")
	linkDir := filepath.Join(env.root, "gb")
	writeFile(t, filepath.Join(linkDir, "target.xml"), "<gameList/>")
	if err := os.Symlink(filepath.Join(linkDir, "target.xml"), filepath.Join(linkDir, "gamelist.xml")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	systems := []scanner.SystemResult{system("nes", invalidDir), system("snes", emptyDir), system("gb", linkDir)}
	if _, err := env.repo.ReplaceScan(context.Background(), scanResult(env.root, systems)); err != nil {
		t.Fatal(err)
	}
	report, err := Analyze(context.Background(), Options{Repo: env.repo, Cache: env.cache})
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"gamelist_invalid", "gamelist_empty", "gamelist_symlink"} {
		if !containsCode(report, code) {
			t.Errorf("missing %s; got %v", code, codesBySeverity(report))
		}
	}
	for _, issue := range report.Issues {
		if issue.Code == "gamelist_invalid" || issue.Code == "gamelist_empty" || issue.Code == "gamelist_symlink" {
			if issue.Severity != SeverityError {
				t.Errorf("%s severity=%s want error", issue.Code, issue.Severity)
			}
		}
	}
}
