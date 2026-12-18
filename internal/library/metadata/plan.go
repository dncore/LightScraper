package metadata

import (
	"strings"
	"time"
	"unicode/utf8"
)

// IncomingFields converts canonical metadata into gamelist field names.
// Empty values are omitted.
func IncomingFields(meta Metadata) map[string]string {
	fields := make(map[string]string)
	set := func(name, value string) {
		value = strings.TrimSpace(value)
		if value != "" {
			fields[name] = value
		}
	}
	set("name", meta.Name)
	set("sortname", meta.SortName)
	set("desc", meta.Description)
	set("genre", meta.Genre)
	set("developer", meta.Developer)
	set("publisher", meta.Publisher)
	set("releasedate", FormatReleaseDate(meta.ReleaseDate))
	set("players", meta.Players)
	set("family", meta.Family)
	set("region", meta.Region)
	set("tags", meta.Tags)
	set("rating", meta.Rating)
	set("lang", meta.Language)
	set("emulator", meta.Emulator)
	set("core", meta.Core)
	for mediaType, value := range meta.Media {
		if mediaType.IsValid() {
			set(string(mediaType), value)
		}
	}
	return fields
}

// FormatReleaseDate converts ISO "YYYY-MM-DD" values to the EmulationStation
// "YYYYMMDDTHHMMSS" form. Values that already contain a time component or do
// not parse are returned unchanged.
func FormatReleaseDate(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "T") {
		return value
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.Format("20060102") + "T000000"
	}
	return value
}

// PlanUpdate computes a deterministic, non-destructive merge plan between
// existing gamelist fields and incoming fields. It never proposes deleting a
// field. Unknown existing fields are ignored and therefore preserved by the
// gamelist writer.
func PlanUpdate(existing, incoming map[string]string, policy UpdatePolicy) UpdatePlan {
	var plan UpdatePlan
	seen := make(map[string]bool, len(FieldOrder))
	for _, field := range FieldOrder {
		seen[field] = true
		newValue := strings.TrimSpace(incoming[field])
		if newValue == "" {
			continue
		}
		oldValue := existing[field]
		change := FieldChange{Field: field, OldValue: oldValue, NewValue: newValue}
		switch {
		case !validXMLText(newValue):
			change.Action = ActionSkipInvalid
		case newValue == oldValue:
			change.Action = ActionSkipUnchanged
		case oldValue == "":
			change.Action = ActionAdd
		case policy.Mode == OverwriteSelected && policy.Selected[field]:
			change.Action = ActionReplace
		default:
			change.Action = ActionSkipExisting
		}
		plan.Changes = append(plan.Changes, change)
	}
	// Any incoming field not covered by FieldOrder is ignored deliberately: it
	// is not part of the known gamelist schema and must not be invented.
	_ = seen
	return plan
}

func validXMLText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if r < 0x20 || r == 0xFFFE || r == 0xFFFF {
			return false
		}
		// Surrogates cannot be represented in valid UTF-8 Go strings.
		if r >= 0xD800 && r <= 0xDFFF {
			return false
		}
	}
	return true
}
