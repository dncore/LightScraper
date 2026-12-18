package metadata

import (
	"reflect"
	"testing"
)

func TestIncomingFieldsAndReleaseDate(t *testing.T) {
	meta := Metadata{
		Name: "Super Mario Bros.", Description: "Platformer", Genre: "Platform",
		Developer: "Nintendo", Publisher: "Nintendo", ReleaseDate: "1985-09-13",
		Players: "1-2", Rating: "0.9", Region: "usa", Language: "en",
		Media: map[MediaType]string{MediaImage: "https://example.invalid/image.png", "bogus": "x"},
	}
	fields := IncomingFields(meta)
	want := map[string]string{
		"name": "Super Mario Bros.", "desc": "Platformer", "genre": "Platform",
		"developer": "Nintendo", "publisher": "Nintendo", "releasedate": "19850913T000000",
		"players": "1-2", "rating": "0.9", "region": "usa", "lang": "en",
		"image": "https://example.invalid/image.png",
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields=%v want %v", fields, want)
	}
	if got := FormatReleaseDate("1985-09-13T00:00:00"); got != "1985-09-13T00:00:00" {
		t.Fatalf("existing ISO timestamp changed: %q", got)
	}
	if got := FormatReleaseDate("not a date"); got != "not a date" {
		t.Fatalf("unparseable date changed: %q", got)
	}
	if got := FormatReleaseDate(""); got != "" {
		t.Fatalf("empty date changed: %q", got)
	}
}

func TestPlanUpdateFillEmptyOnlyNeverOverwrites(t *testing.T) {
	existing := map[string]string{
		"name":        "My Custom Name",
		"desc":        "already there",
		"developer":   "",
		"image":       "./images/custom.png",
		"unknown_tag": "keep me",
	}
	incoming := map[string]string{
		"name":        "Provider Name",
		"desc":        "already there",
		"developer":   "Nintendo",
		"publisher":   "Nintendo",
		"genre":       "Platform",
		"image":       "https://example.invalid/image.png",
		"bogus_field": "ignored",
	}
	plan := PlanUpdate(existing, incoming, UpdatePolicy{})
	actions := map[string]ChangeAction{}
	for _, change := range plan.Changes {
		actions[change.Field] = change.Action
	}
	want := map[string]ChangeAction{
		"name":      ActionSkipExisting,
		"desc":      ActionSkipUnchanged,
		"developer": ActionAdd,
		"publisher": ActionAdd,
		"genre":     ActionAdd,
		"image":     ActionSkipExisting,
	}
	if !reflect.DeepEqual(actions, want) {
		t.Fatalf("actions=%v want %v", actions, want)
	}
	writes := plan.Writes()
	if len(writes) != 3 {
		t.Fatalf("writes=%v want 3", writes)
	}
	// FieldOrder puts genre before publisher; developer is after genre? The
	// exact order is name, desc, genre, developer, publisher, image.
	if writes[0].Field != "genre" || writes[1].Field != "developer" || writes[2].Field != "publisher" {
		t.Fatalf("unexpected write order: %+v", writes)
	}
	if _, exists := actions["bogus_field"]; exists {
		t.Fatalf("unknown field must not be planned")
	}
	if _, exists := actions["unknown_tag"]; exists {
		t.Fatalf("existing unknown field must be untouched")
	}
}

func TestPlanUpdateOverwriteSelected(t *testing.T) {
	existing := map[string]string{"name": "Old", "desc": "Old description", "image": "./old.png"}
	incoming := map[string]string{"name": "New", "desc": "New description", "image": "./new.png", "publisher": "Pub"}
	policy := UpdatePolicy{Mode: OverwriteSelected, Selected: map[string]bool{"name": true, "image": true}}
	plan := PlanUpdate(existing, incoming, policy)
	actions := map[string]ChangeAction{}
	for _, change := range plan.Changes {
		actions[change.Field] = change.Action
	}
	if actions["name"] != ActionReplace || actions["image"] != ActionReplace {
		t.Fatalf("selected fields not replaced: %v", actions)
	}
	if actions["desc"] != ActionSkipExisting {
		t.Fatalf("unselected existing field must be skipped: %v", actions)
	}
	if actions["publisher"] != ActionAdd {
		t.Fatalf("empty field must be added: %v", actions)
	}
}

func TestPlanUpdateSkipsInvalidXMLValues(t *testing.T) {
	plan := PlanUpdate(nil, map[string]string{"name": "bad\x00value", "desc": "ok"}, UpdatePolicy{})
	if len(plan.Changes) != 2 {
		t.Fatalf("changes=%+v", plan.Changes)
	}
	if plan.Changes[0].Field != "name" || plan.Changes[0].Action != ActionSkipInvalid {
		t.Fatalf("invalid value not skipped: %+v", plan.Changes[0])
	}
	if len(plan.Writes()) != 1 || plan.Writes()[0].Field != "desc" {
		t.Fatalf("writes=%+v", plan.Writes())
	}
}
