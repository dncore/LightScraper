package screenscraper

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

func TestSystemIDMapping(t *testing.T) {
	cases := map[string]string{
		"nes": "3", "NES": "3", "snes": "4", "megadrive": "1", "genesis": "1",
		"gb": "9", "gbc": "10", "gba": "12", "n64": "14", "psx": "57",
		"ps2": "58", "saturn": "22", "dreamcast": "23", "mame": "75",
		"": "", "unknown-system": "",
	}
	for input, want := range cases {
		if got := SystemID(input); got != want {
			t.Errorf("SystemID(%q)=%q want %q", input, got, want)
		}
	}
}

func TestGameMappingFromFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/game.json")
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Response struct {
			Jeu json.RawMessage `json:"jeu"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}
	game, err := parseRawGame(response.Response.Jeu)
	if err != nil {
		t.Fatal(err)
	}
	meta := gameToMetadata(game)
	if meta.ProviderID != "screenscraper" || meta.ProviderGameID != "101" {
		t.Fatalf("provider identity: %+v", meta)
	}
	if meta.Name != "DemoQuest" || meta.Description != "A demo adventure." {
		t.Fatalf("name/description: %+v", meta)
	}
	if meta.ReleaseDate != "1990-05-01" || meta.Developer != "Demo Studio" || meta.Publisher != "Demo Publishing" {
		t.Fatalf("dates/companies: %+v", meta)
	}
	if meta.Genre != "Adventure" || meta.Players != "1" || meta.Rating != "0.80" || meta.Family != "Demo Family" {
		t.Fatalf("genre/players/rating/family: %+v", meta)
	}
	if meta.Region != "japan,usa,europe" {
		t.Fatalf("region=%q", meta.Region)
	}
	wantMedia := map[metadata.MediaType]string{
		metadata.MediaImage:   "https://media.example.invalid/ss-us.png",
		metadata.MediaBoxart:  "https://media.example.invalid/box.png",
		metadata.MediaMarquee: "https://media.example.invalid/wheel.png",
		metadata.MediaVideo:   "https://media.example.invalid/video.mp4",
	}
	if !reflect.DeepEqual(meta.Media, wantMedia) {
		t.Fatalf("media=%v want %v", meta.Media, wantMedia)
	}

	candidate := gameToCandidate(game, "nes")
	if candidate.Title != "DemoQuest" || candidate.SystemID != "nes" {
		t.Fatalf("candidate=%+v", candidate)
	}
	if len(candidate.AltTitles) != 2 {
		t.Fatalf("alt titles=%v", candidate.AltTitles)
	}
	if candidate.Rating != "0.80" || candidate.Developer != "Demo Studio" {
		t.Fatalf("candidate fields=%+v", candidate)
	}
}

func TestExtractTextVariants(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`"plain"`, "plain"},
		{`42`, "42"},
		{`{"text":"inner"}`, "inner"},
		{`{"noms":[{"langue":"fr","text":"Aventure"},{"langue":"en","text":"Adventure"}]}`, "Adventure"},
		{`[{"text":"RPG"},{"text":"Action"}]`, "RPG, Action"},
		{`{"text":""}`, ""},
		{`null`, ""},
		{`true`, ""},
	}
	for _, tc := range cases {
		if got := extractText(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("extractText(%s)=%q want %q", tc.raw, got, tc.want)
		}
	}
}

func TestFormatRatingAndDate(t *testing.T) {
	if got := formatRating(json.RawMessage(`{"text":"18"}`)); got != "0.90" {
		t.Fatalf("rating 18 => %q", got)
	}
	if got := formatRating(json.RawMessage(`{"text":"0.5"}`)); got != "0.50" {
		t.Fatalf("rating 0.5 => %q", got)
	}
	if got := formatRating(json.RawMessage(`{"text":"bad"}`)); got != "" {
		t.Fatalf("bad rating => %q", got)
	}
	if got := normalizeDate("1990-04-01T00:00:00"); got != "1990-04-01" {
		t.Fatalf("date=%q", got)
	}
	if got := normalizeDate("1990"); got != "1990" {
		t.Fatalf("year=%q", got)
	}
}

func TestMediaRejectsNonHTTPAndKeepsBestRegion(t *testing.T) {
	media := mapMedia([]mediaEntry{
		{Type: "ss", Region: "jp", URL: "https://media.example.invalid/jp.png"},
		{Type: "ss", Region: "wor", URL: "https://media.example.invalid/wor.png"},
		{Type: "ss", Region: "us", URL: "https://media.example.invalid/us.png"},
		{Type: "fanart", Region: "us", URL: "javascript:alert(1)"},
		{Type: "fanart", Region: "us", URL: "file:///etc/passwd"},
	})
	if media[metadata.MediaImage] != "https://media.example.invalid/wor.png" {
		t.Fatalf("world region should win: %v", media[metadata.MediaImage])
	}
	if _, exists := media[metadata.MediaFanart]; exists {
		t.Fatalf("invalid URL scheme must be dropped: %v", media)
	}
}
