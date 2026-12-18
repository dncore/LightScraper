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
