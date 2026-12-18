package gamelist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddEntryPreservesExistingBytesAndEscapesValues(t *testing.T) {
	source := `<?xml version="1.0"?>
<gameList>
  <game preserve="yes">
    <path>./old.nes</path>
    <name>Old</name>
  </game>
</gameList>
`
	doc, err := Parse(t.TempDir(), []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	index, err := doc.AddEntry(NewEntry{
		Kind: EntryGame,
		Path: "./sub/New & Game.nes",
		Fields: []NewField{
			{Name: "name", Value: "New <Title> & Co"},
			{Name: "desc", Value: "Line 1\nLine 2"},
			{Name: "image", Value: "./images/New.png"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if index != 1 || doc.EntryCount() != 2 {
		t.Fatalf("index=%d count=%d", index, doc.EntryCount())
	}
	field, ok := doc.Field(index, "name", 0)
	if !ok || field.Value != "New <Title> & Co" {
		t.Fatalf("field=%+v ok=%v", field, ok)
	}
	if doc.Entries[index].Path.Raw != "./sub/New & Game.nes" || doc.Entries[index].Path.Status != PathRelative {
		t.Fatalf("path=%+v", doc.Entries[index].Path)
	}
	// New entries cannot be edited via SetField/AddField.
	if err := doc.SetField(index, "name", 0, "x"); !errors.Is(err, ErrUnsupportedMutation) {
		t.Fatalf("SetField pending err=%v", err)
	}
	if err := doc.AddField(index, "genre", "x"); !errors.Is(err, ErrUnsupportedMutation) {
		t.Fatalf("AddField pending err=%v", err)
	}

	output, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	oldBlock := "<game preserve=\"yes\">\n    <path>./old.nes</path>\n    <name>Old</name>\n  </game>"
	if !strings.Contains(string(output), oldBlock) {
		t.Fatalf("existing block changed:\n%s", output)
	}
	text := string(output)
	for _, want := range []string{
		"<path>./sub/New &amp; Game.nes</path>",
		"<name>New &lt;Title&gt; &amp; Co</name>",
		"<desc>Line 1&#xA;Line 2</desc>",
		"<image>./images/New.png</image>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
	reparsed, err := Parse(doc.SystemDir, output)
	if err != nil {
		t.Fatal(err)
	}
	if reparsed.EntryCount() != 2 || reparsed.Entries[1].Path.Raw != "./sub/New & Game.nes" {
		t.Fatalf("reparsed=%+v", reparsed.Entries)
	}
	if field, ok := reparsed.Field(1, "desc", 0); !ok || field.Value != "Line 1\nLine 2" {
		t.Fatalf("desc roundtrip=%+v ok=%v", field, ok)
	}
	again, err := reparsed.Marshal()
	if err != nil || string(again) != text {
		t.Fatalf("marshal is not stable: err=%v", err)
	}
}

func TestAddEntryToSelfClosingRoot(t *testing.T) {
	for _, source := range []string{`<gameList parentHash="abc"/>`, `<gameList />`, `<gameList></gameList>`} {
		doc, err := Parse(t.TempDir(), []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"One", "Two"} {
			if _, err := doc.AddEntry(NewEntry{Path: "./" + name + ".nes", Fields: []NewField{{Name: "name", Value: name}}}); err != nil {
				t.Fatal(err)
			}
		}
		output, err := doc.Marshal()
		if err != nil {
			t.Fatalf("source %q: %v", source, err)
		}
		reparsed, err := Parse(doc.SystemDir, output)
		if err != nil {
			t.Fatalf("reparse %q: %v\n%s", source, err, output)
		}
		if reparsed.EntryCount() != 2 {
			t.Fatalf("source %q entries=%d\n%s", source, reparsed.EntryCount(), output)
		}
		hasHash := false
		for _, attr := range reparsed.RootAttributes {
			if attr.Name.Local == "parentHash" && attr.Value == "abc" {
				hasHash = true
			}
		}
		if strings.Contains(source, "parentHash") && !hasHash {
			t.Fatalf("parentHash attribute lost:\n%s", output)
		}
		if reparsed.Entries[1].Fields[1].Value != "Two" {
			t.Fatalf("fields wrong: %+v", reparsed.Entries[1].Fields)
		}
	}
}

func TestAddEntryWithNamespacePrefixAndDefaultNamespace(t *testing.T) {
	prefixed := `<a:gameList xmlns:a="urn:test"><a:game><a:path>./old.nes</a:path></a:game></a:gameList>`
	doc, err := Parse(t.TempDir(), []byte(prefixed))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.AddEntry(NewEntry{Path: "./new.nes", Fields: []NewField{{Name: "name", Value: "New"}}}); err != nil {
		t.Fatal(err)
	}
	output, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), "<a:game>") || !strings.Contains(string(output), "<a:path>./new.nes</a:path>") {
		t.Fatalf("prefix not preserved: %s", output)
	}
	reparsed, err := Parse(doc.SystemDir, output)
	if err != nil || reparsed.EntryCount() != 2 {
		t.Fatalf("reparse err=%v count=%d", err, reparsed.EntryCount())
	}
	if reparsed.Entries[1].Name.Prefix != "a" || reparsed.Entries[1].Name.Namespace != "urn:test" {
		t.Fatalf("namespace=%+v", reparsed.Entries[1].Name)
	}

	defaultNS := `<gameList xmlns="urn:test"><game><path>./old.nes</path></game></gameList>`
	doc, err = Parse(t.TempDir(), []byte(defaultNS))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.AddEntry(NewEntry{Path: "./new.nes"}); err != nil {
		t.Fatal(err)
	}
	output, err = doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err = Parse(doc.SystemDir, output)
	if err != nil || reparsed.EntryCount() != 2 || reparsed.Entries[1].Name.Namespace != "urn:test" {
		t.Fatalf("default namespace err=%v entries=%+v", err, reparsed.Entries)
	}
}

func TestAddEntryValidation(t *testing.T) {
	doc, err := Parse(t.TempDir(), []byte("<gameList>\n</gameList>\n"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		entry NewEntry
		want  error
	}{
		{NewEntry{Path: ""}, ErrInvalidValue},
		{NewEntry{Path: "bad\x00path"}, ErrInvalidValue},
		{NewEntry{Path: "./a.nes", Kind: "other"}, ErrUnsupportedMutation},
		{NewEntry{Path: "./a.nes", Fields: []NewField{{Name: "path", Value: "x"}}}, ErrInvalidFieldName},
		{NewEntry{Path: "./a.nes", Fields: []NewField{{Name: "unknown", Value: "x"}}}, ErrUnknownField},
		{NewEntry{Path: "./a.nes", Fields: []NewField{{Name: "name", Value: "a"}, {Name: "name", Value: "b"}}}, ErrInvalidFieldName},
		{NewEntry{Path: "./a.nes", Fields: []NewField{{Name: "name", Value: "bad\x01"}}}, ErrInvalidValue},
		{NewEntry{Path: "./a.nes", Fields: []NewField{{Name: "1bad", Value: "x"}}}, ErrInvalidFieldName},
	}
	for i, tc := range cases {
		if _, err := doc.AddEntry(tc.entry); !errors.Is(err, tc.want) {
			t.Errorf("case %d err=%v want %v", i, err, tc.want)
		}
	}
	if doc.EntryCount() != 0 {
		t.Fatal("invalid entries must not be appended")
	}
	// Folder entries are allowed.
	if _, err := doc.AddEntry(NewEntry{Kind: EntryFolder, Path: "./folder", Fields: []NewField{{Name: "name", Value: "Folder"}}}); err != nil {
		t.Fatal(err)
	}
	output, err := doc.Marshal()
	if err != nil || !strings.Contains(string(output), "<folder>") {
		t.Fatalf("folder err=%v\n%s", err, output)
	}
}

func TestCreateAndSaveNew(t *testing.T) {
	systemDir := t.TempDir()
	doc, err := Create(systemDir)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Stale() {
		t.Fatal("new document must not be stale")
	}
	if _, err := doc.Save(context.Background(), SaveOptions{}); !errors.Is(err, ErrSaveNoSource) {
		t.Fatalf("Save on new doc err=%v", err)
	}
	if _, err := doc.AddEntry(NewEntry{
		Path: "./Game.nes",
		Fields: []NewField{
			{Name: "name", Value: "Game"},
			{Name: "image", Value: "./images/Game-image.png"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	result, err := doc.SaveNew(context.Background(), SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != CommitCommitted || !result.SnapshotCurrent || !result.Changed || result.Path != filepath.Join(systemDir, "gamelist.xml") {
		t.Fatalf("result=%+v", result)
	}
	if doc.Stale() {
		t.Fatal("document should be current after SaveNew")
	}
	content, err := os.ReadFile(filepath.Join(systemDir, "gamelist.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "<path>./Game.nes</path>") || !strings.Contains(string(content), "<image>./images/Game-image.png</image>") {
		t.Fatalf("content:\n%s", content)
	}
	reparsed, err := Parse(systemDir, content)
	if err != nil || reparsed.EntryCount() != 1 {
		t.Fatalf("reparse err=%v", err)
	}

	// Saving again with SaveNew is rejected because the document is now loaded.
	if _, err := doc.SaveNew(context.Background(), SaveOptions{}); !errors.Is(err, ErrSaveNoSource) {
		t.Fatalf("second SaveNew err=%v", err)
	}
	// Create refuses when the file exists.
	if _, err := Create(systemDir); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("Create existing err=%v", err)
	}
	// The document can now be edited and saved through the normal path.
	if err := doc.SetField(0, "name", 0, "Renamed"); err != nil {
		t.Fatal(err)
	}
	result, err = doc.Save(context.Background(), SaveOptions{})
	if err != nil || result.Status != CommitCommitted || result.BackupPath == "" {
		t.Fatalf("subsequent Save result=%+v err=%v", result, err)
	}
	updated, _ := os.ReadFile(filepath.Join(systemDir, "gamelist.xml"))
	if !strings.Contains(string(updated), "<name>Renamed</name>") {
		t.Fatalf("rename not saved:\n%s", updated)
	}
}

func TestSaveNewRefusesConcurrentTargetCreation(t *testing.T) {
	systemDir := t.TempDir()
	doc, err := Create(systemDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.AddEntry(NewEntry{Path: "./A.nes", Fields: []NewField{{Name: "name", Value: "A"}}}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(systemDir, "gamelist.xml")
	existing := "<gameList><game><path>./other.nes</path></game></gameList>"
	if err := os.WriteFile(target, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = doc.SaveNew(context.Background(), SaveOptions{})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("err=%v want ErrAlreadyExists", err)
	}
	content, _ := os.ReadFile(target)
	if string(content) != existing {
		t.Fatal("SaveNew overwrote an existing gamelist.xml")
	}
	entries, _ := os.ReadDir(systemDir)
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestCreateValidation(t *testing.T) {
	if _, err := Create(""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty dir err=%v", err)
	}
	if _, err := Create(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing dir err=%v", err)
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(file); !errors.Is(err, ErrSystemDirNotDir) {
		t.Fatalf("file as dir err=%v", err)
	}
}
