package metadata

import (
	"reflect"
	"testing"
)

func TestParseROMName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want ParsedName
	}{
		{
			name: "region and good dump",
			in:   "Super Mario Bros. (USA) [!].nes",
			want: ParsedName{
				Raw: "Super Mario Bros. (USA) [!].nes", Title: "Super Mario Bros", Normalized: "super mario bros",
				Regions: []string{"usa"}, Tags: []string{"!"},
			},
		},
		{
			name: "disc revision and region",
			in:   "Final Fantasy VII (Disc 1) (USA) (Rev 1).cue",
			want: ParsedName{
				Raw: "Final Fantasy VII (Disc 1) (USA) (Rev 1).cue", Title: "Final Fantasy VII", Normalized: "final fantasy vii",
				Regions: []string{"usa"}, Disc: "1", Revision: "1",
			},
		},
		{
			name: "multilingual languages sorted",
			in:   "Pokemon - Version Bleue (France) (En,Fr,De).gb",
			want: ParsedName{
				Raw: "Pokemon - Version Bleue (France) (En,Fr,De).gb", Title: "Pokemon - Version Bleue", Normalized: "pokemon version bleue",
				Regions: []string{"france"}, Languages: []string{"de", "en", "fr"},
			},
		},
		{
			name: "ampersand and version",
			in:   "Sonic & Knuckles (World) (v1.2).md",
			want: ParsedName{
				Raw: "Sonic & Knuckles (World) (v1.2).md", Title: "Sonic & Knuckles", Normalized: "sonic and knuckles",
				Regions: []string{"world"}, Version: "1.2",
			},
		},
		{
			name: "translation tag preserved",
			in:   "Some Game [T+Eng].zip",
			want: ParsedName{
				Raw: "Some Game [T+Eng].zip", Title: "Some Game", Normalized: "some game",
				Tags: []string{"T+Eng"},
			},
		},
		{
			name: "backslash path separator",
			in:   `C:\roms\Metroid (Europe).nes`,
			want: ParsedName{
				Raw: `C:\roms\Metroid (Europe).nes`, Title: "Metroid", Normalized: "metroid",
				Regions: []string{"europe"},
			},
		},
		{
			name: "no extension and decimal title",
			in:   "Sonic 3.5",
			want: ParsedName{Raw: "Sonic 3.5", Title: "Sonic 3.5", Normalized: "sonic 3 5"},
		},
		{
			name: "empty brackets and unknown tag kept",
			in:   "Game () (Special Edition).nes",
			want: ParsedName{
				Raw: "Game () (Special Edition).nes", Title: "Game", Normalized: "game",
				Tags: []string{"", "Special Edition"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseROMName(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseROMName(%q)\n got: %+v\nwant: %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseROMNameUnmatchedBracketsDoNotPanic(t *testing.T) {
	for _, input := range []string{"", "(", "[", "Game (USA", "Game [T+Eng", "Game ((Nested))"} {
		parsed := ParseROMName(input)
		if parsed.Raw != input {
			t.Fatalf("raw=%q want %q", parsed.Raw, input)
		}
		if input != "" && parsed.Title == "" {
			t.Fatalf("title must not be empty for %q", input)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	tests := map[string]string{
		"Les Schtroumpfs & Compagnie": "les schtroumpfs and compagnie",
		"Pokémon":                     "pokemon",
		"  Crash  Bandicoot!!  ":      "crash bandicoot",
		"Super Mario Bros.":           "super mario bros",
		"Écran—Tactile":               "ecran tactile",
		"Underscore_Name":             "underscore name",
		"":                            "",
	}
	for input, want := range tests {
		if got := NormalizeTitle(input); got != want {
			t.Errorf("NormalizeTitle(%q)=%q want %q", input, got, want)
		}
		if again := NormalizeTitle(NormalizeTitle(input)); again != NormalizeTitle(input) {
			t.Errorf("NormalizeTitle is not idempotent for %q", input)
		}
	}
}
