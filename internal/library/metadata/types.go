// Package metadata defines LightScraper's canonical game metadata model,
// ROM filename parsing, deterministic candidate matching, and non-destructive
// gamelist update planning.
package metadata

import "strings"

// MediaType is one EmulationStation/Batocera media field name. The string
// values are the exact gamelist.xml element names.
type MediaType string

const (
	MediaImage     MediaType = "image"
	MediaThumbnail MediaType = "thumbnail"
	MediaMarquee   MediaType = "marquee"
	MediaVideo     MediaType = "video"
	MediaFanart    MediaType = "fanart"
	MediaTitleshot MediaType = "titleshot"
	MediaManual    MediaType = "manual"
	MediaMagazine  MediaType = "magazine"
	MediaMap       MediaType = "map"
	MediaBezel     MediaType = "bezel"
	MediaCartridge MediaType = "cartridge"
	MediaBoxart    MediaType = "boxart"
	MediaBoxback   MediaType = "boxback"
	MediaWheel     MediaType = "wheel"
	MediaMix       MediaType = "mix"
)

// MediaTypes lists every supported media type in deterministic gamelist order.
var MediaTypes = []MediaType{
	MediaImage, MediaThumbnail, MediaMarquee, MediaVideo, MediaFanart,
	MediaTitleshot, MediaBoxart, MediaBoxback, MediaWheel, MediaCartridge,
	MediaBezel, MediaMap, MediaManual, MediaMagazine, MediaMix,
}

// IsValid reports whether t is a supported media type.
func (t MediaType) IsValid() bool {
	for _, known := range MediaTypes {
		if t == known {
			return true
		}
	}
	return false
}

// Metadata is the canonical game metadata exchanged between providers,
// matching, persistence, and gamelist planning. Optional fields use the empty
// string when unknown; Media maps a gamelist media field to a remote URL or a
// previously stored value supplied by the caller.
type Metadata struct {
	ProviderID     string
	ProviderGameID string
	Name           string
	SortName       string
	Description    string
	Rating         string // decimal in [0,1], e.g. "0.85"
	ReleaseDate    string // ISO date "YYYY-MM-DD"
	Developer      string
	Publisher      string
	Genre          string
	Players        string
	Family         string
	Region         string
	Tags           string
	Language       string
	Emulator       string
	Core           string
	Media          map[MediaType]string
}

// Clone returns a deep copy of m.
func (m Metadata) Clone() Metadata {
	copy := m
	if m.Media != nil {
		copy.Media = make(map[MediaType]string, len(m.Media))
		for key, value := range m.Media {
			copy.Media[key] = value
		}
	}
	return copy
}

// Candidate is a provider search result that may match a ROM.
type Candidate struct {
	ProviderID     string
	GameID         string
	SystemID       string // provider/Batocera system id when known
	Title          string
	AltTitles      []string
	Regions        []string
	ReleaseDate    string
	Developer      string
	Publisher      string
	Genre          string
	Players        string
	Rating         string
	Description    string
	Media          map[MediaType]string
	MatchScore     float64 // set by Match; ignored as input
	MatchedTitle   string  // title/alt title that produced the best score
	MatchedByAlias bool
}

// Query is the ROM-side information used for matching.
type Query struct {
	SystemID string
	FileName string
	Size     int64
	CRC32    string
	MD5      string
}

// ParsedName is the structured result of parsing a ROM filename.
type ParsedName struct {
	Raw        string
	Title      string
	Normalized string
	Regions    []string
	Languages  []string
	Revision   string
	Version    string
	Disc       string
	Tags       []string
}

// MatchStatus classifies the outcome of matching a ROM against candidates.
type MatchStatus string

const (
	MatchAuto      MatchStatus = "auto"      // confidently auto-accept
	MatchAmbiguous MatchStatus = "ambiguous" // requires human review
	MatchNone      MatchStatus = "none"      // no plausible candidate
)

// MatchReason explains why a MatchStatus was chosen.
type MatchReason string

const (
	ReasonExactTitle      MatchReason = "exact_title"
	ReasonCloseTitle      MatchReason = "close_title"
	ReasonAmbiguousScores MatchReason = "ambiguous_close_scores"
	ReasonBelowThreshold  MatchReason = "below_review_threshold"
	ReasonNoCandidates    MatchReason = "no_candidates"
)

// ScoredCandidate is a candidate with its computed score.
type ScoredCandidate struct {
	Candidate Candidate
	Score     float64
}

// MatchResult is the deterministic result of Match.
type MatchResult struct {
	Status       MatchStatus
	Reason       MatchReason
	Score        float64
	Best         *ScoredCandidate
	Alternatives []ScoredCandidate
}

// UpdatePolicy controls how incoming metadata is merged with existing gamelist
// fields. The zero value is FillEmptyOnly: existing non-empty user values are
// never overwritten.
type UpdatePolicy struct {
	Mode     UpdateMode
	Selected map[string]bool // fields allowed to overwrite when Mode == OverwriteSelected
}

// UpdateMode is the overwrite strategy for PlanUpdate.
type UpdateMode int

const (
	// FillEmptyOnly writes only fields that are missing or empty.
	FillEmptyOnly UpdateMode = iota
	// OverwriteSelected writes fields that are empty plus fields named in Selected.
	OverwriteSelected
)

// ChangeAction describes what PlanUpdate will do with a single field.
type ChangeAction string

const (
	ActionAdd           ChangeAction = "add"
	ActionReplace       ChangeAction = "replace"
	ActionSkipExisting  ChangeAction = "skip_existing"
	ActionSkipUnchanged ChangeAction = "skip_unchanged"
	ActionSkipInvalid   ChangeAction = "skip_invalid"
)

// FieldChange is one auditable metadata update decision.
type FieldChange struct {
	Field    string
	OldValue string
	NewValue string
	Action   ChangeAction
}

// UpdatePlan is an ordered, deterministic set of field decisions.
type UpdatePlan struct {
	Changes []FieldChange
}

// Writes returns the changes that should be applied to the gamelist.
func (p UpdatePlan) Writes() []FieldChange {
	var writes []FieldChange
	for _, change := range p.Changes {
		if change.Action == ActionAdd || change.Action == ActionReplace {
			writes = append(writes, change)
		}
	}
	return writes
}

// FieldOrder is the deterministic gamelist field order used for planning and
// applying metadata. It mirrors the Batocera/EmulationStation field names.
var FieldOrder = []string{
	"name", "sortname", "desc", "genre", "developer", "publisher",
	"releasedate", "players", "family", "region", "tags", "rating", "lang",
	"emulator", "core",
	"image", "thumbnail", "marquee", "video", "fanart", "titleshot",
	"boxart", "boxback", "wheel", "cartridge", "bezel", "map", "manual",
	"magazine", "mix",
}

// trimSpace is a small helper used across the package.
func trimSpace(value string) string {
	return strings.TrimSpace(value)
}
