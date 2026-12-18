package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/scanner"
)

func benchmarkScanResult(total int) scanner.ScanResult {
	finished := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	result := scanner.ScanResult{Root: "/roms", FinishedAt: finished}
	systems := 10
	perSystem := total / systems
	for s := 0; s < systems; s++ {
		systemID := fmt.Sprintf("sys%02d", s)
		system := scanner.SystemResult{
			ID: systemID, Path: "/roms/" + systemID, Extensions: []string{".nes", ".zip"},
		}
		for i := 0; i < perSystem; i++ {
			rel := fmt.Sprintf("Game %05d (USA).nes", i)
			system.ROMs = append(system.ROMs, scanner.ROMEntry{
				SystemID: systemID, Name: rel, RelativePath: rel, Extension: ".nes",
				AbsolutePath: "/roms/" + systemID + "/" + rel, SizeBytes: 1024,
				ModTime: finished, DisplayName: rel,
			})
		}
		system.ROMCount = len(system.ROMs)
		result.Systems = append(result.Systems, system)
	}
	return result
}

func BenchmarkReplaceScanDataset(b *testing.B) {
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("roms_%d", size), func(b *testing.B) {
			dbStore, err := database.Open(filepath.Join(b.TempDir(), "bench.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer dbStore.Close()
			repo := New(dbStore.DB())
			scanResult := benchmarkScanResult(size)
			b.ResetTimer()
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				summary, err := repo.ReplaceScan(context.Background(), scanResult)
				if err != nil {
					b.Fatal(err)
				}
				if summary.ROMs != size {
					b.Fatalf("persisted %d ROMs, want %d", summary.ROMs, size)
				}
			}
		})
	}
}

func BenchmarkListROMsPage(b *testing.B) {
	dbStore, err := database.Open(filepath.Join(b.TempDir(), "page.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer dbStore.Close()
	repo := New(dbStore.DB())
	if _, err := repo.ReplaceScan(context.Background(), benchmarkScanResult(10000)); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		roms, total, err := repo.ListROMs(context.Background(), ROMFilter{Limit: 100, Offset: 5000})
		if err != nil || total != 10000 || len(roms) != 100 {
			b.Fatalf("unexpected page result: len=%d total=%d err=%v", len(roms), total, err)
		}
	}
}
