package metadata

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

var (
	revisionPattern = regexp.MustCompile(`(?i)^rev(?:ision)?\s*([a-z0-9]+)$`)
	versionPattern  = regexp.MustCompile(`(?i)^v(?:er(?:sion)?)?\.?\s*(\d+(?:\.\d+)*)$`)
	discPattern     = regexp.MustCompile(`(?i)^(?:disc|disk|cd|side)\s*([0-9]+|[a-z])$`)
	statusPattern   = regexp.MustCompile(`(?i)^(?:!|b\d*|h\d*|t.*|p\d*|o\d*|a\d*|f\d*|u|![a-z]\d*)$`)
)

var regionTokens = map[string]string{
	"usa": "usa", "us": "usa", "u": "usa", "united states": "usa",
	"europe": "europe", "eur": "europe", "e": "europe",
	"japan": "japan", "jp": "japan", "j": "japan",
	"world": "world", "w": "world",
	"asia": "asia", "australia": "australia", "aus": "australia",
	"germany": "germany", "france": "france", "spain": "spain",
	"italy": "italy", "brazil": "brazil", "korea": "korea",
	"china": "china", "taiwan": "taiwan", "netherlands": "netherlands",
	"sweden": "sweden", "canada": "canada", "uk": "uk", "russia": "russia",
	"unknown": "unknown", "scandinavia": "scandinavia", "denmark": "denmark",
	"norway": "norway", "finland": "finland", "poland": "poland",
	"portugal": "portugal", "greece": "greece", "turkey": "turkey",
	"india": "india", "mexico": "mexico", "argentina": "argentina",
}

var languageTokens = map[string]bool{
	"en": true, "fr": true, "de": true, "es": true, "it": true, "nl": true,
	"pt": true, "sv": true, "no": true, "nb": true, "da": true, "fi": true,
	"pl": true, "ru": true, "ja": true, "ko": true, "kr": true, "zh": true,
	"cn": true, "tw": true, "hu": true, "cs": true, "el": true, "tr": true,
	"ar": true, "he": true, "hi": true, "id": true, "th": true, "vi": true,
	"uk": true, "ro": true, "sk": true, "sr": true, "hr": true, "bg": true,
	"ca": true, "eu": true, "gl": true, "fa": true,
}

// ParseROMName splits a ROM filename into a cleaned title and structured tags.
// It never drops the raw input and never panics on malformed brackets.
func ParseROMName(fileName string) ParsedName {
	raw := fileName
	base := normalizeSeparators(fileName)
	if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
		base = base[slash+1:]
	}
	base = strings.TrimRight(base, " ")
	if ext := path.Ext(base); ext != "" && len(ext) < 12 {
		// Only treat a short final suffix as an extension so titles like
		// "Sonic 3.5" are not truncated. Known ROM extensions are longer or
		// match the usual pattern.
		if isLikelyExtension(ext) {
			base = strings.TrimSuffix(base, ext)
		}
	}

	parsed := ParsedName{Raw: raw}
	var titleBuilder strings.Builder
	for index := 0; index < len(base); {
		ch := base[index]
		if ch != '(' && ch != '[' {
			titleBuilder.WriteByte(ch)
			index++
			continue
		}
		closeCh := byte(')')
		if ch == '[' {
			closeCh = ']'
		}
		end := strings.IndexByte(base[index+1:], closeCh)
		if end < 0 {
			// Unmatched bracket: keep the rest literally in the title.
			titleBuilder.WriteString(base[index:])
			break
		}
		content := strings.TrimSpace(base[index+1 : index+1+end])
		parsed.consumeTag(content)
		titleBuilder.WriteByte(' ')
		index += end + 2
	}

	title := collapseSpaces(titleBuilder.String())
	title = strings.Trim(title, " \t-_.+")
	if title == "" {
		title = collapseSpaces(base)
	}
	parsed.Title = title
	parsed.Normalized = NormalizeTitle(title)
	parsed.Regions = uniqueSorted(parsed.Regions)
	parsed.Languages = uniqueSorted(parsed.Languages)
	return parsed
}

func (p *ParsedName) consumeTag(content string) {
	if content == "" {
		p.Tags = append(p.Tags, content)
		return
	}
	if match := revisionPattern.FindStringSubmatch(content); match != nil {
		p.Revision = match[1]
		return
	}
	if match := versionPattern.FindStringSubmatch(content); match != nil {
		p.Version = match[1]
		return
	}
	if match := discPattern.FindStringSubmatch(content); match != nil {
		p.Disc = strings.ToLower(match[1])
		return
	}
	if regions, ok := parseRegionTag(content); ok {
		p.Regions = append(p.Regions, regions...)
		return
	}
	if languages, ok := parseLanguageTag(content); ok {
		p.Languages = append(p.Languages, languages...)
		return
	}
	if statusPattern.MatchString(content) {
		p.Tags = append(p.Tags, content)
		return
	}
	p.Tags = append(p.Tags, content)
}

func parseRegionTag(content string) ([]string, bool) {
	parts := splitTagTokens(content)
	if len(parts) == 0 {
		return nil, false
	}
	var regions []string
	for _, part := range parts {
		token := strings.ToLower(strings.TrimSpace(part))
		canonical, ok := regionTokens[token]
		if !ok {
			return nil, false
		}
		regions = append(regions, canonical)
	}
	return regions, true
}

func parseLanguageTag(content string) ([]string, bool) {
	parts := splitTagTokens(content)
	if len(parts) == 0 {
		return nil, false
	}
	var languages []string
	for _, part := range parts {
		token := strings.ToLower(strings.TrimSpace(part))
		if !languageTokens[token] {
			return nil, false
		}
		languages = append(languages, token)
	}
	return languages, true
}

func splitTagTokens(content string) []string {
	replacer := strings.NewReplacer("/", ",", "+", ",", "&", ",", "|", ",")
	normalized := replacer.Replace(content)
	return strings.FieldsFunc(normalized, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r) && false
	})
}

func normalizeSeparators(value string) string {
	value = strings.ReplaceAll(value, "\\", "/")
	return value
}

func isLikelyExtension(ext string) bool {
	ext = strings.TrimPrefix(ext, ".")
	if len(ext) < 2 || len(ext) > 10 {
		return false
	}
	for _, r := range ext {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func collapseSpaces(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	// Insertion sort keeps this small helper dependency-free and deterministic.
	for i := 1; i < len(result); i++ {
		for j := i; j > 0 && result[j] < result[j-1]; j-- {
			result[j], result[j-1] = result[j-1], result[j]
		}
	}
	return result
}

var foldMap = map[rune]string{
	'á': "a", 'à': "a", 'â': "a", 'ä': "a", 'ã': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ī': "i", 'į': "i",
	'ó': "o", 'ò': "o", 'ô': "o", 'ö': "o", 'õ': "o", 'ø': "o", 'ō': "o", 'ő': "o",
	'ú': "u", 'ù': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u", 'ű': "u",
	'ý': "y", 'ÿ': "y", 'ñ': "n", 'ń': "n", 'ň': "n", 'ç': "c", 'ć': "c", 'č': "c",
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th",
	'Á': "a", 'À': "a", 'Â': "a", 'Ä': "a", 'Ã': "a", 'Å': "a", 'Ā': "a",
	'É': "e", 'È': "e", 'Ê': "e", 'Ë': "e", 'Ē': "e",
	'Í': "i", 'Ì': "i", 'Î': "i", 'Ï': "i", 'Ī': "i",
	'Ó': "o", 'Ò': "o", 'Ô': "o", 'Ö': "o", 'Õ': "o", 'Ø': "o",
	'Ú': "u", 'Ù': "u", 'Û': "u", 'Ü': "u", 'Ū': "u",
	'Ý': "y", 'Ñ': "n", 'Ç': "c", 'Ł': "l", 'Đ': "d", 'Æ': "ae", 'Œ': "oe",
}

// NormalizeTitle produces the comparison key used for title matching:
// diacritics folded, lower-cased, "&" expanded to "and", punctuation turned
// into spaces, whitespace collapsed.
func NormalizeTitle(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if folded, ok := foldMap[r]; ok {
			builder.WriteString(folded)
			continue
		}
		switch {
		case r == '&':
			builder.WriteString(" and ")
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			builder.WriteRune(unicode.ToLower(r))
		default:
			builder.WriteByte(' ')
		}
	}
	return collapseSpaces(builder.String())
}
