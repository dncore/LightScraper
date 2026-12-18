package metadata

import (
	"fmt"
	"testing"
)

func BenchmarkNormalizeTitle(b *testing.B) {
	input := "Pokémon Stadium 2 (Europe) (En,Fr,De)"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = NormalizeTitle(input)
	}
}

func BenchmarkParseROMName(b *testing.B) {
	input := "The Legend of Zelda - A Link to the Past (USA) (Rev 1) [!].sfc"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = ParseROMName(input)
	}
}

func BenchmarkMatchThirtyCandidates(b *testing.B) {
	candidates := make([]Candidate, 0, 30)
	for i := 0; i < 30; i++ {
		candidates = append(candidates, Candidate{
			ProviderID: "bench", GameID: fmt.Sprintf("%d", i+1), SystemID: "snes",
			Title: fmt.Sprintf("Different Game Title %d", i),
		})
	}
	candidates[17] = Candidate{
		ProviderID: "bench", GameID: "target", SystemID: "snes",
		Title: "The Legend of Zelda - A Link to the Past", Regions: []string{"usa"},
	}
	query := Query{SystemID: "snes", FileName: "The Legend of Zelda - A Link to the Past (USA) (Rev 1).sfc"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result := Match(query, candidates)
		if result.Status != MatchAuto {
			b.Fatalf("unexpected match status: %s", result.Status)
		}
	}
}

func BenchmarkMatchWorkload(b *testing.B) {
	candidates := make([]Candidate, 0, 30)
	for i := 0; i < 30; i++ {
		candidates = append(candidates, Candidate{
			ProviderID: "bench", GameID: fmt.Sprintf("game-%d", i), SystemID: "nes",
			Title: fmt.Sprintf("Benchmark Game %d", i), Regions: []string{"usa"},
		})
	}
	for _, size := range []int{1000, 10000, 50000} {
		b.Run(fmt.Sprintf("queries_%d", size), func(b *testing.B) {
			queries := make([]Query, size)
			for i := 0; i < size; i++ {
				queries[i] = Query{
					SystemID: "nes",
					FileName: fmt.Sprintf("Benchmark Game %d (USA) (Rev 1).nes", i%30),
				}
			}
			b.ResetTimer()
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				auto := 0
				for i := 0; i < size; i++ {
					result := Match(queries[i], candidates)
					if result.Status == MatchAuto {
						auto++
					}
				}
				if auto != size {
					b.Fatalf("auto matched %d of %d", auto, size)
				}
			}
		})
	}
}
