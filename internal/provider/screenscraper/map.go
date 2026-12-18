package screenscraper

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

type nameEntry struct {
	Region string `json:"region"`
	Text   string `json:"text"`
}

type synopsisEntry struct {
	Langue string `json:"langue"`
	Text   string `json:"text"`
}

type mediaEntry struct {
	Type   string `json:"type"`
	Region string `json:"region"`
	URL    string `json:"url"`
	Format string `json:"format"`
}

type rawSystem struct {
	ID   json.RawMessage `json:"id"`
	Noms []nameEntry     `json:"noms"`
}

type rawGame struct {
	ID          json.RawMessage `json:"id"`
	Noms        []nameEntry     `json:"noms"`
	Synopsis    []synopsisEntry `json:"synopsis"`
	Dates       []nameEntry     `json:"dates"`
	Editeur     json.RawMessage `json:"editeur"`
	Developpeur json.RawMessage `json:"developpeur"`
	Genre       json.RawMessage `json:"genre"`
	Genres      json.RawMessage `json:"genres"`
	Joueurs     json.RawMessage `json:"joueurs"`
	Note        json.RawMessage `json:"note"`
	Famille     json.RawMessage `json:"famille"`
	Medias      []mediaEntry    `json:"medias"`
	Systeme     rawSystem       `json:"systeme"`
}

func parseRawGame(data []byte) (rawGame, error) {
	var game rawGame
	if err := json.Unmarshal(data, &game); err != nil {
		return rawGame{}, err
	}
	return game, nil
}

var nameRegionPriority = []string{"wor", "us", "eu", "jp", "fr", "de", "es", "it", "br", "kr", "cn", "tw", "au"}

var languagePriority = []string{"en", "fr", "de", "es", "it", "ja", "pt", "ru", "zh", "ko"}

var regionNameMap = map[string]string{
	"wor": "world", "us": "usa", "eu": "europe", "jp": "japan",
	"fr": "france", "de": "germany", "es": "spain", "it": "italy",
	"br": "brazil", "kr": "korea", "cn": "china", "tw": "taiwan",
	"au": "australia", "uk": "uk", "nl": "netherlands", "se": "sweden",
	"ca": "canada", "ru": "russia", "as": "asia",
}

func priorityIndex(value string, order []string) int {
	value = strings.ToLower(strings.TrimSpace(value))
	for i, item := range order {
		if item == value {
			return i
		}
	}
	return len(order) + 1
}

func pickName(entries []nameEntry) string {
	best := ""
	bestRank := 1 << 30
	for _, entry := range entries {
		text := strings.TrimSpace(entry.Text)
		if text == "" {
			continue
		}
		rank := priorityIndex(entry.Region, nameRegionPriority)
		if rank < bestRank {
			best = text
			bestRank = rank
		}
	}
	return best
}

func alternateNames(entries []nameEntry, primary string) []string {
	seen := map[string]bool{strings.ToLower(primary): true}
	var result []string
	for _, entry := range entries {
		text := strings.TrimSpace(entry.Text)
		if text == "" {
			continue
		}
		key := strings.ToLower(text)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, text)
	}
	return result
}

func pickSynopsis(entries []synopsisEntry) string {
	best := ""
	bestRank := 1 << 30
	for _, entry := range entries {
		text := strings.TrimSpace(entry.Text)
		if text == "" {
			continue
		}
		rank := priorityIndex(entry.Langue, languagePriority)
		if rank < bestRank {
			best = text
			bestRank = rank
		}
	}
	return best
}

func pickDate(entries []nameEntry) string {
	best := ""
	bestRank := 1 << 30
	for _, entry := range entries {
		text := normalizeDate(entry.Text)
		if text == "" {
			continue
		}
		rank := priorityIndex(entry.Region, nameRegionPriority)
		if rank < bestRank {
			best = text
			bestRank = rank
		}
	}
	return best
}

func normalizeDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 10 && value[4] == '-' && value[7] == '-' {
		candidate := value[:10]
		if _, err := strconv.Atoi(candidate[:4]); err == nil {
			return candidate
		}
	}
	return value
}

// extractText decodes ScreenScraper's flexible text fields: a plain string, a
// number, an object with "text", or an object/array containing "noms".
func extractText(raw json.RawMessage) string {
	return extractTextWithLangs(raw, languagePriority)
}

func extractTextWithLangs(raw json.RawMessage, langs []string) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	switch trimmed[0] {
	case '"':
		var value string
		if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
			return strings.TrimSpace(value)
		}
		return ""
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &object); err != nil {
			return ""
		}
		if textRaw, ok := object["text"]; ok {
			if text := extractTextWithLangs(textRaw, langs); text != "" {
				return text
			}
		}
		if nomsRaw, ok := object["noms"]; ok {
			if text := pickLocalizedText(nomsRaw, langs); text != "" {
				return text
			}
		}
		if nameRaw, ok := object["nom"]; ok {
			return extractTextWithLangs(nameRaw, langs)
		}
		return ""
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return ""
		}
		var values []string
		seen := make(map[string]bool)
		for _, item := range items {
			text := extractTextWithLangs(item, langs)
			if text == "" || seen[text] {
				continue
			}
			seen[text] = true
			values = append(values, text)
		}
		return strings.Join(values, ", ")
	default:
		// Numeric (or boolean) scalar.
		if _, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return trimmed
		}
		return ""
	}
}

func pickLocalizedText(raw json.RawMessage, langs []string) string {
	var entries []struct {
		Text   string `json:"text"`
		Langue string `json:"langue"`
		Lang   string `json:"lang"`
		Region string `json:"region"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return ""
	}
	best := ""
	bestRank := 1 << 30
	for _, entry := range entries {
		text := strings.TrimSpace(entry.Text)
		if text == "" {
			continue
		}
		code := entry.Langue
		if code == "" {
			code = entry.Lang
		}
		if code == "" {
			code = entry.Region
		}
		rank := priorityIndex(code, langs)
		if rank < bestRank {
			best = text
			bestRank = rank
		}
	}
	return best
}

func formatRating(raw json.RawMessage) string {
	text := extractText(raw)
	if text == "" {
		return ""
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value < 0 {
		return ""
	}
	if value > 1 {
		value = value / 20
	}
	if value > 1 {
		value = 1
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func canonicalRegions(codes []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, code := range codes {
		canonical, ok := regionNameMap[strings.ToLower(strings.TrimSpace(code))]
		if !ok || seen[canonical] {
			continue
		}
		seen[canonical] = true
		result = append(result, canonical)
	}
	return result
}

func regionsFromGame(game rawGame) []string {
	var codes []string
	for _, entry := range game.Noms {
		codes = append(codes, entry.Region)
	}
	for _, entry := range game.Dates {
		codes = append(codes, entry.Region)
	}
	return canonicalRegions(codes)
}

var screenscraperMediaTypes = map[string]metadata.MediaType{
	"ss":               metadata.MediaImage,
	"screenshot":       metadata.MediaImage,
	"sstitle":          metadata.MediaTitleshot,
	"box-2d":           metadata.MediaBoxart,
	"box2d":            metadata.MediaBoxart,
	"box-back":         metadata.MediaBoxback,
	"box-arriere":      metadata.MediaBoxback,
	"wheel":            metadata.MediaMarquee,
	"wheel-hd":         metadata.MediaMarquee,
	"marquee":          metadata.MediaMarquee,
	"fanart":           metadata.MediaFanart,
	"video":            metadata.MediaVideo,
	"video-normalized": metadata.MediaVideo,
	"video-snap":       metadata.MediaVideo,
	"manuel":           metadata.MediaManual,
	"manual":           metadata.MediaManual,
	"magazine":         metadata.MediaMagazine,
	"map":              metadata.MediaMap,
	"bezel":            metadata.MediaBezel,
	"support":          metadata.MediaCartridge,
	"cartridge":        metadata.MediaCartridge,
	"mix":              metadata.MediaMix,
	"mixrbv":           metadata.MediaMix,
}

func mapMedia(medias []mediaEntry) map[metadata.MediaType]string {
	result := make(map[metadata.MediaType]string)
	bestRank := make(map[metadata.MediaType]int)
	for _, entry := range medias {
		mediaType, ok := screenscraperMediaTypes[strings.ToLower(strings.TrimSpace(entry.Type))]
		if !ok {
			continue
		}
		rawURL := strings.TrimSpace(entry.URL)
		if !validMediaURL(rawURL) {
			continue
		}
		rank := priorityIndex(entry.Region, nameRegionPriority)
		if current, exists := bestRank[mediaType]; exists && current <= rank {
			continue
		}
		bestRank[mediaType] = rank
		result[mediaType] = rawURL
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func validMediaURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func gameIDOf(game rawGame) string {
	return extractText(game.ID)
}

func genreOf(game rawGame) string {
	if text := extractText(game.Genre); text != "" {
		return text
	}
	return extractText(game.Genres)
}

func gameToCandidate(game rawGame, systemID string) metadata.Candidate {
	gameID := gameIDOf(game)
	primary := pickName(game.Noms)
	return metadata.Candidate{
		ProviderID:  "screenscraper",
		GameID:      gameID,
		SystemID:    systemID,
		Title:       primary,
		AltTitles:   alternateNames(game.Noms, primary),
		Regions:     regionsFromGame(game),
		ReleaseDate: pickDate(game.Dates),
		Developer:   extractText(game.Developpeur),
		Publisher:   extractText(game.Editeur),
		Genre:       genreOf(game),
		Players:     extractText(game.Joueurs),
		Rating:      formatRating(game.Note),
		Description: pickSynopsis(game.Synopsis),
		Media:       mapMedia(game.Medias),
	}
}

func gameToMetadata(game rawGame) metadata.Metadata {
	gameID := gameIDOf(game)
	primary := pickName(game.Noms)
	return metadata.Metadata{
		ProviderID:     "screenscraper",
		ProviderGameID: gameID,
		Name:           primary,
		Description:    pickSynopsis(game.Synopsis),
		Rating:         formatRating(game.Note),
		ReleaseDate:    pickDate(game.Dates),
		Developer:      extractText(game.Developpeur),
		Publisher:      extractText(game.Editeur),
		Genre:          genreOf(game),
		Players:        extractText(game.Joueurs),
		Family:         extractText(game.Famille),
		Region:         strings.Join(regionsFromGame(game), ","),
		Media:          mapMedia(game.Medias),
	}
}
