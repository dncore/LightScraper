package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/scanner"
)

func newRepo(t *testing.T) *Repository {
	t.Helper()
	store, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return New(store.DB())
}

func sampleScan(root string, romSets map[string][]string) scanner.ScanResult {
	finished := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	result := scanner.ScanResult{Root: root, FinishedAt: finished}
	for systemID, paths := range romSets {
		system := scanner.SystemResult{ID: systemID, Path: root + "/" + systemID, Extensions: []string{".nes", ".zip"}}
		for index, rel := range paths {
			system.ROMs = append(system.ROMs, scanner.ROMEntry{
				SystemID: systemID, Name: filepath.Base(rel), RelativePath: rel, Extension: filepath.Ext(rel),
				AbsolutePath: root + "/" + systemID + "/" + rel, SizeBytes: int64(1000 + index),
				ModTime: finished, DisplayName: rel,
			})
		}
		system.ROMCount = len(system.ROMs)
		result.Systems = append(result.Systems, system)
	}
	return result
}

func TestSettings(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	if _, ok, err := repo.GetSetting(ctx, "rom_root"); err != nil || ok {
		t.Fatalf("missing setting ok=%v err=%v", ok, err)
	}
	if err := repo.SetSetting(ctx, "rom_root", "/tmp/roms"); err != nil {
		t.Fatal(err)
	}
	value, ok, err := repo.GetSetting(ctx, "rom_root")
	if err != nil || !ok || value != "/tmp/roms" {
		t.Fatalf("value=%q ok=%v err=%v", value, ok, err)
	}
	if err := repo.SetSetting(ctx, "rom_root", "/tmp/other"); err != nil {
		t.Fatal(err)
	}
	value, _, _ = repo.GetSetting(ctx, "rom_root")
	if value != "/tmp/other" {
		t.Fatalf("update failed: %q", value)
	}
}

func TestReplaceScanPreservesStateAndMarksMissing(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	first := sampleScan("/roms", map[string][]string{
		"nes":  {"Super Mario Bros.nes", "Metroid.nes"},
		"snes": {"Chrono Trigger.sfc"},
	})
	summary, err := repo.ReplaceScan(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Systems != 2 || summary.ROMs != 3 || summary.MissingSystems != 0 || summary.MissingROMs != 0 {
		t.Fatalf("summary=%+v", summary)
	}
	systems, err := repo.ListSystems(ctx, false)
	if err != nil || len(systems) != 2 || systems[0].ID != "nes" || systems[0].ROMCount != 2 {
		t.Fatalf("systems=%+v err=%v", systems, err)
	}
	if len(systems[0].Extensions) != 2 || systems[0].Extensions[0] != ".nes" {
		t.Fatalf("extensions=%v", systems[0].Extensions)
	}
	roms, total, err := repo.ListROMs(ctx, ROMFilter{SystemID: "nes"})
	if err != nil || total != 2 || len(roms) != 2 {
		t.Fatalf("roms=%+v total=%d err=%v", roms, total, err)
	}
	var mario ROM
	for _, candidate := range roms {
		if candidate.Name == "Super Mario Bros.nes" {
			mario = candidate
		}
	}
	if mario.ID == 0 || mario.DisplayName != "Super Mario Bros.nes" || !mario.Present {
		t.Fatalf("mario=%+v all=%+v", mario, roms)
	}

	// Attach metadata and media.
	matchErr := repo.UpdateROMMatch(ctx, mario.ID, ROMMatchUpdate{
		Metadata:    &metadata.Metadata{ProviderID: "mock", ProviderGameID: "1", Name: "Super Mario Bros.", Media: map[metadata.MediaType]string{metadata.MediaImage: "https://cdn.example.invalid/mario.png"}},
		MatchStatus: "auto", MatchScore: 0.99, MatchReason: "exact_title", ProviderID: "mock", ProviderGameID: "1",
		Candidates: []metadata.ScoredCandidate{{Candidate: metadata.Candidate{GameID: "1", Title: "Super Mario Bros."}, Score: 0.99}},
		ScrapedAt:  "2026-12-18T10:00:00Z",
	})
	if matchErr != nil {
		t.Fatal(matchErr)
	}
	_, err = repo.UpsertMediaAsset(ctx, MediaAsset{ROMID: mario.ID, MediaType: "image", SourceURL: "https://cdn.example.invalid/mario.png", CachePath: "nes/aa/x.png", SHA256: "abc", State: MediaDownloaded, SizeBytes: 10})
	if err != nil {
		t.Fatal(err)
	}

	// Second scan removes Metroid and the snes system, modifies nothing else.
	second := sampleScan("/roms", map[string][]string{"nes": {"Super Mario Bros.nes", "New Game.nes"}})
	summary, err = repo.ReplaceScan(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Systems != 1 || summary.ROMs != 2 || summary.MissingSystems != 1 || summary.MissingROMs != 2 {
		t.Fatalf("second summary=%+v", summary)
	}
	marioAgain, err := repo.GetROM(ctx, mario.ID)
	if err != nil {
		t.Fatal(err)
	}
	if marioAgain.Metadata == nil || marioAgain.Metadata.Name != "Super Mario Bros." || marioAgain.MatchStatus != "auto" || marioAgain.MatchScore != 0.99 {
		t.Fatalf("metadata not preserved: %+v", marioAgain)
	}
	if len(marioAgain.Candidates) != 1 || marioAgain.Candidates[0].Candidate.GameID != "1" {
		t.Fatalf("candidates not preserved: %+v", marioAgain.Candidates)
	}
	all, total, err := repo.ListROMs(ctx, ROMFilter{IncludeMissing: true})
	if err != nil || total != 4 {
		t.Fatalf("including missing total=%d err=%v", total, err)
	}
	if len(all) != 4 {
		t.Fatalf("expected 4 roms with limit default, got %d", len(all))
	}
	missing, total, _ := repo.ListROMs(ctx, ROMFilter{IncludeMissing: true, SystemID: "snes"})
	if total != 1 || len(missing) != 1 || missing[0].Present {
		t.Fatalf("missing snes roms=%+v", missing)
	}
	systems, _ = repo.ListSystems(ctx, true)
	if len(systems) != 2 || systems[1].ID != "snes" || systems[1].Present {
		t.Fatalf("missing systems=%+v", systems)
	}
}

func TestListROMsFiltersAndPagination(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	_, err := repo.ReplaceScan(ctx, sampleScan("/roms", map[string][]string{
		"nes":  {"Alpha 100%.nes", "Beta.nes", "Gamma.nes"},
		"snes": {"Alpha.sfc"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	roms, total, err := repo.ListROMs(ctx, ROMFilter{Search: "alpha"})
	if err != nil || total != 2 || len(roms) != 2 {
		t.Fatalf("search total=%d roms=%v err=%v", total, roms, err)
	}
	// A literal percent sign must not behave as a wildcard.
	roms, total, _ = repo.ListROMs(ctx, ROMFilter{Search: "100%"})
	if total != 1 || roms[0].Name != "Alpha 100%.nes" {
		t.Fatalf("percent search total=%d roms=%v", total, roms)
	}
	// Unscraped filter and pagination.
	_, unscraped, _ := repo.ListROMs(ctx, ROMFilter{MatchStatus: "unscraped"})
	if unscraped != 4 {
		t.Fatalf("unscraped=%d", unscraped)
	}
	page, total, _ := repo.ListROMs(ctx, ROMFilter{Limit: 2, Offset: 2})
	if total != 4 || len(page) != 2 || page[0].RelativePath != "Gamma.nes" {
		t.Fatalf("page=%v total=%d", page, total)
	}
}

func TestROMErrorsAndMediaAssets(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	_, _ = repo.ReplaceScan(ctx, sampleScan("/roms", map[string][]string{"nes": {"A.nes"}}))
	roms, _, _ := repo.ListROMs(ctx, ROMFilter{})
	id := roms[0].ID

	if err := repo.SetROMError(ctx, id, "rate limited"); err != nil {
		t.Fatal(err)
	}
	rom, _ := repo.GetROM(ctx, id)
	if rom.LastError != "rate limited" {
		t.Fatalf("last error=%q", rom.LastError)
	}
	if err := repo.SetROMError(ctx, 99999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing rom error=%v", err)
	}
	if _, err := repo.GetROM(ctx, 99999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing rom err=%v", err)
	}
	if err := repo.UpdateROMMatch(ctx, 99999, ROMMatchUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing rom err=%v", err)
	}

	_, err := repo.UpsertMediaAsset(ctx, MediaAsset{ROMID: id, MediaType: "boxart", SourceURL: "https://cdn.example.invalid/a.png", State: MediaPending})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpsertMediaAsset(ctx, MediaAsset{ROMID: id, MediaType: "boxart", SourceURL: "https://cdn.example.invalid/a.png", CachePath: "nes/xx/a.png", SHA256: "abc", State: MediaDownloaded, SizeBytes: 12, Width: 2, Height: 3})
	if err != nil {
		t.Fatal(err)
	}
	assets, err := repo.ListMediaAssets(ctx, id)
	if err != nil || len(assets) != 1 || assets[0].State != MediaDownloaded || assets[0].Width != 2 {
		t.Fatalf("assets=%+v err=%v", assets, err)
	}
	bySystem, err := repo.ListMediaAssetsBySystem(ctx, "nes")
	if err != nil || len(bySystem) != 1 {
		t.Fatalf("bySystem=%+v err=%v", bySystem, err)
	}
	if err := repo.DeleteMediaAsset(ctx, id, "boxart"); err != nil {
		t.Fatal(err)
	}
	assets, _ = repo.ListMediaAssets(ctx, id)
	if len(assets) != 0 {
		t.Fatalf("assets after delete=%v", assets)
	}
}

func TestApplyLog(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	for _, field := range []string{"name", "image"} {
		if err := repo.AddApplyLog(ctx, ApplyLogEntry{SystemID: "nes", ROMID: 1, RelativePath: "A.nes", Field: field, Action: "add", NewValue: "x", BackupPath: "gamelist.xml.bak.x"}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := repo.ListApplyLog(ctx, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if entries[0].Field != "image" || entries[0].BackupPath == "" || entries[0].AppliedAt == "" {
		t.Fatalf("unexpected first entry=%+v", entries[0])
	}
}

func TestGetSystem(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	if _, err := repo.GetSystem(ctx, "nes"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
	_, _ = repo.ReplaceScan(ctx, sampleScan("/roms", map[string][]string{"nes": {"A.nes"}}))
	system, err := repo.GetSystem(ctx, "nes")
	if err != nil || system.ID != "nes" || system.Path != "/roms/nes" {
		t.Fatalf("system=%+v err=%v", system, err)
	}
}
