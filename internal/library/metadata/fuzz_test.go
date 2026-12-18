package metadata

import "testing"

func FuzzParseROMName(f *testing.F) {
	for _, seed := range []string{"Super Mario Bros. (USA) [!].nes", "[T+Eng] Game (Rev 1)", "(((", ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		parsed := ParseROMName(input)
		if parsed.Raw != input {
			t.Fatalf("raw changed")
		}
		_ = NormalizeTitle(parsed.Title)
	})
}

func FuzzMatchScoreBounds(f *testing.F) {
	f.Add("Metroid (USA).nes", "Metroid", "snes")
	f.Add("A", "B", "nes")
	f.Fuzz(func(t *testing.T, file, title, system string) {
		result := Match(Query{SystemID: "nes", FileName: file}, []Candidate{{ProviderID: "p", GameID: "g", SystemID: system, Title: title}})
		if result.Score < 0 || result.Score > 1 {
			t.Fatalf("score out of bounds: %v", result.Score)
		}
	})
}
