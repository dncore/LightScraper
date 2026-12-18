package scanner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// buildBenchmarkLibrary writes a synthetic Batocera-style library containing
// total ROM files spread across 10 systems, each with a valid _info.txt.
func buildBenchmarkLibrary(tb testing.TB, total int) string {
	tb.Helper()
	root := tb.TempDir()
	systems := 10
	perSystem := total / systems
	for s := 0; s < systems; s++ {
		dir := filepath.Join(root, fmt.Sprintf("sys%02d", s))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "_info.txt"),
			[]byte("ROM files extensions accepted: \".nes .zip\"\n"), 0o644); err != nil {
			tb.Fatal(err)
		}
		for i := 0; i < perSystem; i++ {
			name := fmt.Sprintf("Game %05d (USA).nes", i)
			if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
				tb.Fatal(err)
			}
		}
	}
	return root
}

func BenchmarkScanDataset(b *testing.B) {
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("roms_%d", size), func(b *testing.B) {
			root := buildBenchmarkLibrary(b, size)
			b.ResetTimer()
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				result, err := Scan(context.Background(), root)
				if err != nil {
					b.Fatal(err)
				}
				if result.Stats.ROMFiles != size {
					b.Fatalf("scanned %d ROMs, want %d", result.Stats.ROMFiles, size)
				}
			}
		})
	}
}
