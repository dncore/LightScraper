package gamelist

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AddEntry records a new game or folder entry to be appended at the end of
// <gameList> by Marshal/Save. Existing entries and bytes are untouched. The
// new entry is visible in Document.Entries immediately, but SetField/AddField
// cannot edit it; supply all fields here instead.
func (d *Document) AddEntry(entry NewEntry) (int, error) {
	if d == nil {
		return 0, ErrEntryIndex
	}
	if d.stale {
		return 0, ErrDocumentStale
	}
	if entry.Kind == "" {
		entry.Kind = EntryGame
	}
	if entry.Kind != EntryGame && entry.Kind != EntryFolder {
		return 0, fmt.Errorf("%w: unsupported entry kind %q", ErrUnsupportedMutation, entry.Kind)
	}
	if entry.Path == "" || !validXMLValue(entry.Path) {
		return 0, fmt.Errorf("%w: path", ErrInvalidValue)
	}
	seen := map[string]bool{}
	for _, field := range entry.Fields {
		if field.Name == "" || !validFieldName(field.Name) {
			return 0, fmt.Errorf("%w: %q", ErrInvalidFieldName, field.Name)
		}
		if field.Name == "path" {
			return 0, fmt.Errorf("%w: path is supplied by NewEntry.Path", ErrInvalidFieldName)
		}
		if _, ok := knownFields[field.Name]; !ok {
			return 0, fmt.Errorf("%w: %q", ErrUnknownField, field.Name)
		}
		if seen[field.Name] {
			return 0, fmt.Errorf("%w: duplicate field %q", ErrInvalidFieldName, field.Name)
		}
		seen[field.Name] = true
		if !validXMLValue(field.Value) {
			return 0, fmt.Errorf("%w: %s", ErrInvalidValue, field.Name)
		}
	}

	index := len(d.Entries)
	entryQName := QName{Prefix: d.Root.Prefix, Namespace: d.Root.Namespace, Local: string(entry.Kind)}
	fields := make([]Field, 0, len(entry.Fields)+1)
	fields = append(fields, Field{
		Name:    QName{Prefix: d.Root.Prefix, Namespace: d.Root.Namespace, Local: "path"},
		Value:   entry.Path,
		Ordinal: 0,
	})
	for _, field := range entry.Fields {
		fields = append(fields, Field{
			Name:    QName{Prefix: d.Root.Prefix, Namespace: d.Root.Namespace, Local: field.Name},
			Value:   field.Value,
			Ordinal: 0,
			Added:   true,
		})
	}
	d.Entries = append(d.Entries, Entry{
		Kind:   entry.Kind,
		Index:  index,
		Name:   entryQName,
		Path:   classifyPath(d.SystemDir, entry.Path),
		Fields: fields,
	})
	d.refs = append(d.refs, entryRef{index: index, pending: true})
	d.pendingEntries = append(d.pendingEntries, entry)
	return index, nil
}

func (d *Document) buildPendingEntriesEdit() (edit, error) {
	root := d.rootEl
	lineEnding := []byte("\n")
	if bytes.Contains(d.source, []byte("\r\n")) {
		lineEnding = []byte("\r\n")
	}
	rootTagName := d.Root.String()
	childPrefix := ""
	if d.Root.Prefix != "" {
		childPrefix = d.Root.Prefix + ":"
	}

	entriesBlock := make([]byte, 0, 256)
	for _, entry := range d.pendingEntries {
		kind := entry.Kind
		if kind == "" {
			kind = EntryGame
		}
		entriesBlock = append(entriesBlock, "  <"...)
		entriesBlock = append(entriesBlock, childPrefix...)
		entriesBlock = append(entriesBlock, string(kind)...)
		entriesBlock = append(entriesBlock, '>', '\n')
		appendField := func(name, value string) {
			entriesBlock = append(entriesBlock, "    <"...)
			entriesBlock = append(entriesBlock, childPrefix...)
			entriesBlock = append(entriesBlock, name...)
			entriesBlock = append(entriesBlock, '>')
			entriesBlock = append(entriesBlock, escapeText(value)...)
			entriesBlock = append(entriesBlock, '<', '/')
			entriesBlock = append(entriesBlock, childPrefix...)
			entriesBlock = append(entriesBlock, name...)
			entriesBlock = append(entriesBlock, '>')
			entriesBlock = append(entriesBlock, lineEnding...)
		}
		appendField("path", entry.Path)
		for _, field := range entry.Fields {
			appendField(field.Name, field.Value)
		}
		entriesBlock = append(entriesBlock, "  </"...)
		entriesBlock = append(entriesBlock, childPrefix...)
		entriesBlock = append(entriesBlock, string(kind)...)
		entriesBlock = append(entriesBlock, '>', '\n')
	}

	var replacement []byte
	var start, end int
	if root.selfClosing {
		start, end = root.start, root.end
		opening := bytes.TrimRight(d.source[root.start:root.end-2], " \t")
		replacement = append(replacement, opening...)
		replacement = append(replacement, '>', '\n')
		replacement = append(replacement, entriesBlock...)
		replacement = append(replacement, '<', '/')
		replacement = append(replacement, rootTagName...)
		replacement = append(replacement, '>')
	} else {
		start, end = root.endTagStart, root.endTagStart
		before := d.source[:root.endTagStart]
		needsLeadingNewline := len(before) > 0 && before[len(before)-1] != '\n'
		if needsLeadingNewline {
			replacement = append(replacement, lineEnding...)
		}
		replacement = append(replacement, entriesBlock...)
		// If the closing tag did not start on its own indented line, add the
		// root indentation before it so the output stays readable.
		lastNewline := bytes.LastIndexByte(before, '\n')
		indentSegment := before[lastNewline+1:]
		if !onlyIndent(indentSegment) {
			replacement = append(replacement, closingIndent(d.source, root)...)
		}
	}
	return edit{
		kind:        editInsert,
		start:       start,
		end:         end,
		replacement: replacement,
		entryIndex:  -1,
		addEntry:    true,
	}, nil
}

func closingIndent(source []byte, root *element) []byte {
	if root.start == 0 {
		return nil
	}
	lineStart := bytes.LastIndexByte(source[:root.start], '\n')
	if lineStart < 0 {
		return nil
	}
	indent := source[lineStart+1 : root.start]
	if onlyIndent(indent) {
		return indent
	}
	return nil
}

func verifyPendingEntries(parsed *Document, pending []NewEntry, startIndex int) error {
	if startIndex < 0 || startIndex+len(pending) > len(parsed.Entries) {
		return fmt.Errorf("%w: pending entry indexes out of range", ErrEdit)
	}
	for offset, expected := range pending {
		actual := parsed.Entries[startIndex+offset]
		kind := expected.Kind
		if kind == "" {
			kind = EntryGame
		}
		if actual.Kind != kind {
			return fmt.Errorf("%w: pending entry %d kind mismatch", ErrEdit, startIndex+offset)
		}
		expectedFields := len(expected.Fields) + 1
		if len(actual.Fields) != expectedFields {
			return fmt.Errorf("%w: pending entry %d field count %d want %d", ErrEdit, startIndex+offset, len(actual.Fields), expectedFields)
		}
		if actual.Fields[0].Name.Local != "path" || actual.Fields[0].Value != expected.Path {
			return fmt.Errorf("%w: pending entry %d path mismatch", ErrEdit, startIndex+offset)
		}
		for i, field := range expected.Fields {
			got := actual.Fields[i+1]
			if got.Name.Local != field.Name || got.Value != field.Value {
				return fmt.Errorf("%w: pending entry %d field %s mismatch", ErrEdit, startIndex+offset, field.Name)
			}
		}
	}
	return nil
}

const newGamelistTemplate = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<gameList>\n</gameList>\n"

// Create prepares a new, empty gamelist Document for systemDir without writing
// anything. The caller appends entries with AddEntry and publishes the file
// atomically with SaveNew. If gamelist.xml already exists, callers should Load
// it instead; Create returns ErrAlreadyExists.
func Create(systemDir string) (*Document, error) {
	if strings.TrimSpace(systemDir) == "" {
		return nil, fmt.Errorf("%w: system directory is required", ErrNotFound)
	}
	absolute, err := filepath.Abs(systemDir)
	if err != nil {
		return nil, fmt.Errorf("gamelist: resolve system directory: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, absolute)
		}
		return nil, fmt.Errorf("gamelist: stat system directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s", ErrSystemDirNotDir, absolute)
	}
	target := filepath.Join(absolute, "gamelist.xml")
	if _, err := os.Lstat(target); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrAlreadyExists, target)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("gamelist: inspect target: %w", err)
	}

	doc, err := Parse(absolute, []byte(newGamelistTemplate))
	if err != nil {
		return nil, err
	}
	doc.createdNew = true
	doc.loadedDir = absolute
	doc.loadedDirInfo = info
	doc.loadedPath = ""
	doc.ops = defaultSaveOperations()
	return doc, nil
}

// SaveNew atomically publishes a Document created by Create. It never
// overwrites an existing gamelist.xml: publication uses an exclusive hard link
// from a fully synced same-directory temporary file, so a concurrent creator
// or editor is never replaced.
func (d *Document) SaveNew(ctx context.Context, opts SaveOptions) (res SaveResult, err error) {
	res = SaveResult{}
	if d == nil {
		return res, ErrSaveNoSource
	}
	if d.stale {
		res.Status = CommitNotCommitted
		return res, ErrDocumentStale
	}
	if !d.createdNew || d.loadedPath != "" || d.loadedDir == "" || d.loadedDirInfo == nil {
		res.Status = CommitNotCommitted
		return res, fmt.Errorf("%w: document was not created for a new gamelist.xml", ErrSaveNoSource)
	}
	if opts.Backup != BackupDefault && opts.Backup != BackupNone {
		return res, fmt.Errorf("%w: invalid backup policy", ErrInvalidSaveOptions)
	}
	if opts.Durability != DurabilityBestEffort && opts.Durability != DurabilityStrict {
		return res, fmt.Errorf("%w: invalid durability policy", ErrInvalidSaveOptions)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := d.checkSystemDir(); err != nil {
		res.Status = CommitNotCommitted
		return res, err
	}
	target := filepath.Join(filepath.Clean(d.loadedDir), "gamelist.xml")
	res.Path = target
	if _, err := os.Lstat(target); err == nil {
		return res, fmt.Errorf("%w: %s", ErrAlreadyExists, target)
	} else if !os.IsNotExist(err) {
		return res, fmt.Errorf("gamelist: inspect target: %w", err)
	}

	output, err := d.marshal(d.loadedDir)
	if err != nil {
		return res, fmt.Errorf("%w: %w", ErrSaveMarshal, err)
	}
	temp, err := d.ops.createTemp(d.loadedDir, "gamelist.xml.tmp-*")
	if err != nil {
		return res, fmt.Errorf("%w: %v", ErrTempCreate, err)
	}
	tempPath := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = temp.Close()
			_ = removeWith(d.ops.remove, tempPath)
		}
	}()
	if err := d.ops.writeFile(temp, output); err != nil {
		return res, fmt.Errorf("%w: %v", ErrTempWrite, err)
	}
	if err := temp.Chmod(0o644); err != nil {
		return res, fmt.Errorf("%w: %v", ErrTempMetadata, err)
	}
	if err := d.ops.syncFile(temp); err != nil {
		return res, fmt.Errorf("%w: %v", ErrTempSync, err)
	}
	tempInfo, err := temp.Stat()
	if err != nil {
		return res, fmt.Errorf("%w: stat temp: %v", ErrTempWrite, err)
	}
	if err := temp.Close(); err != nil {
		return res, fmt.Errorf("%w: close temp: %v", ErrTempWrite, err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return res, ctxErr
	}
	// Publish exclusively: os.Link fails if target exists, so an existing
	// gamelist.xml can never be replaced by SaveNew.
	if err := os.Link(tempPath, target); err != nil {
		if os.IsExist(err) {
			return res, fmt.Errorf("%w: %s", ErrAlreadyExists, target)
		}
		return res, fmt.Errorf("%w: %v", ErrCreatePublish, err)
	}
	cleanup = false
	_ = removeWith(d.ops.remove, tempPath)

	// Verify the published file and switch the Document to a loaded snapshot.
	current, readErr := readStableFile(target, tempInfo)
	if readErr != nil {
		res.Status = CommitCommitted
		res.SnapshotCurrent = false
		d.markStale(readErr)
		return res, fmt.Errorf("%w: %w", ErrSnapshotRefreshFailed, readErr)
	}
	expectedHash := sha256.Sum256(output)
	if !bytes.Equal(current.data, output) || current.hash != expectedHash {
		res.Status = CommitCommitted
		res.SnapshotCurrent = false
		d.markStale(ErrPostCommitVerify)
		return res, ErrPostCommitVerify
	}
	parsed, parseErr := Parse(d.loadedDir, current.data)
	if parseErr != nil {
		res.Status = CommitCommitted
		res.SnapshotCurrent = false
		d.markStale(parseErr)
		return res, fmt.Errorf("%w: %w", ErrSnapshotRefreshFailed, parseErr)
	}
	d.source = current.data
	d.refs = parsed.refs
	d.Entries = parsed.Entries
	d.Root = parsed.Root
	d.RootAttributes = parsed.RootAttributes
	d.Other = parsed.Other
	d.rootEl = parsed.rootEl
	d.edits = nil
	d.pendingEntries = nil
	d.loadedPath = target
	d.loadedFileInfo = current.info
	d.loadedHash = current.hash
	d.loadedSize = current.info.Size()
	d.loadedMode = current.info.Mode()
	d.loadedMtime = current.info.ModTime()
	d.SourceHash = current.hash
	d.createdNew = false
	d.stale = false
	d.staleReason = nil
	d.Path = target

	if syncErr := d.ops.syncDir(d.loadedDir); syncErr != nil {
		res.Warnings = append(res.Warnings, fmt.Errorf("%w: %v", ErrDirSyncAfterReplace, syncErr))
	}
	res.Status = CommitCommitted
	res.Changed = true
	res.SnapshotCurrent = true
	return res, nil
}

// sortNewEntryFields is a small helper kept for deterministic callers that
// want to construct NewEntry fields in FieldOrder.
func sortNewEntryFields(fields []NewField, order []string) []NewField {
	rank := make(map[string]int, len(order))
	for i, name := range order {
		rank[name] = i
	}
	result := append([]NewField(nil), fields...)
	sort.SliceStable(result, func(i, j int) bool {
		ri, iok := rank[result[i].Name]
		rj, jok := rank[result[j].Name]
		if !iok {
			ri = len(order)
		}
		if !jok {
			rj = len(order)
		}
		return ri < rj
	})
	return result
}
