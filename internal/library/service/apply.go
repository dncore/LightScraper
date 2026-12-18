package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/dncore/lightscraper/internal/library/gamelist"
	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/tasks"
)

// ApplyOptions controls how matched metadata is written into gamelist.xml.
// With no OverwriteFields, existing non-empty user fields are never changed.
type ApplyOptions struct {
	SystemID             string   `json:"systemId,omitempty"`
	OverwriteFields      []string `json:"overwriteFields,omitempty"`
	OverwriteMedia       bool     `json:"overwriteMedia,omitempty"`
	DisableCreateMissing bool     `json:"disableCreateMissing,omitempty"`
}

// ApplySummary reports the outcome of one apply task.
type ApplySummary struct {
	SystemsProcessed int      `json:"systemsProcessed"`
	SystemsFailed    int      `json:"systemsFailed"`
	EntriesAdded     int      `json:"entriesAdded"`
	FieldsAdded      int      `json:"fieldsAdded"`
	FieldsReplaced   int      `json:"fieldsReplaced"`
	FieldsSkipped    int      `json:"fieldsSkipped"`
	MediaCopied      int      `json:"mediaCopied"`
	Issues           []string `json:"issues,omitempty"`
	Backups          []string `json:"backups,omitempty"`
}

// StartApply validates options, confirms there is matched work, and queues an
// apply task.
func (s *Service) StartApply(ctx context.Context, opts ApplyOptions) (tasks.Task, error) {
	known := make(map[string]bool, len(metadata.FieldOrder))
	for _, field := range metadata.FieldOrder {
		known[field] = true
	}
	for _, field := range opts.OverwriteFields {
		if !known[field] {
			return tasks.Task{}, fmt.Errorf("library: unknown overwrite field %q", field)
		}
	}
	targets, err := s.applyTargets(ctx, opts.SystemID)
	if err != nil {
		return tasks.Task{}, err
	}
	total := 0
	for _, system := range targets {
		total += len(system.roms)
	}
	if total == 0 {
		return tasks.Task{}, ErrNothingToApply
	}
	return s.tasks.Enqueue(ctx, TaskApply, opts)
}

type systemTargets struct {
	system store.System
	roms   []store.ROM
}

func (s *Service) applyTargets(ctx context.Context, systemID string) ([]systemTargets, error) {
	var systems []store.System
	if systemID != "" {
		system, err := s.repo.GetSystem(ctx, systemID)
		if err != nil {
			return nil, err
		}
		systems = []store.System{system}
	} else {
		all, err := s.repo.ListSystems(ctx, false)
		if err != nil {
			return nil, err
		}
		systems = all
	}
	var result []systemTargets
	for _, system := range systems {
		roms, err := s.gatherROMs(ctx, system.ID, "", true)
		if err != nil {
			return nil, err
		}
		var matched []store.ROM
		for _, rom := range roms {
			if (rom.MatchStatus == "auto" || rom.MatchStatus == "manual") && rom.Metadata != nil {
				matched = append(matched, rom)
			}
		}
		if len(matched) > 0 {
			result = append(result, systemTargets{system: system, roms: matched})
		}
	}
	return result, nil
}

func (s *Service) runApplyTask(ctx context.Context, task tasks.Task, report tasks.Reporter) error {
	var opts ApplyOptions
	if len(task.Payload) > 0 {
		if err := json.Unmarshal(task.Payload, &opts); err != nil {
			return fmt.Errorf("library: invalid apply payload: %w", err)
		}
	}
	targets, err := s.applyTargets(ctx, opts.SystemID)
	if err != nil {
		return err
	}
	total := 0
	for _, target := range targets {
		total += len(target.roms)
	}
	if total == 0 {
		return ErrNothingToApply
	}
	summary := ApplySummary{Issues: []string{}, Backups: []string{}}
	processed := 0
	if err := report.Progress(0, total, "Applying metadata to gamelist.xml"); err != nil {
		return err
	}
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.applySystem(ctx, target, opts, &summary, report, &processed, total); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			summary.SystemsFailed++
			summary.Issues = append(summary.Issues, fmt.Sprintf("%s: %v", target.system.ID, err))
			continue
		}
	}
	encoded, _ := json.Marshal(summary)
	_ = s.repo.SetSetting(ctx, SettingApplySummary, string(encoded))
	message := fmt.Sprintf("Applied metadata: %d systems, +%d entries, +%d fields, %d replaced, %d media copied",
		summary.SystemsProcessed, summary.EntriesAdded, summary.FieldsAdded, summary.FieldsReplaced, summary.MediaCopied)
	if err := report.Progress(total, total, message); err != nil {
		return err
	}
	if summary.SystemsProcessed == 0 && summary.SystemsFailed > 0 {
		return fmt.Errorf("library: apply failed for %d systems: %s", summary.SystemsFailed, strings.Join(summary.Issues, "; "))
	}
	return nil
}

func (s *Service) applySystem(
	ctx context.Context,
	target systemTargets,
	opts ApplyOptions,
	summary *ApplySummary,
	report tasks.Reporter,
	processed *int,
	total int,
) error {
	systemDir := target.system.Path
	info, err := os.Stat(systemDir)
	if err != nil {
		return fmt.Errorf("system directory unavailable: %w", err)
	}
	if !info.IsDir() {
		return errors.New("system path is not a directory")
	}

	targetPath := filepath.Join(systemDir, "gamelist.xml")
	isNewDoc := false
	var doc *gamelist.Document
	if _, statErr := os.Lstat(targetPath); statErr == nil {
		doc, err = gamelist.Load(systemDir)
		if err != nil {
			return fmt.Errorf("load existing gamelist.xml: %w", err)
		}
	} else if os.IsNotExist(statErr) {
		if opts.DisableCreateMissing {
			for range target.roms {
				(*processed)++
				_ = report.Progress(*processed, total, "Skipped systems without gamelist.xml")
			}
			summary.SystemsProcessed++
			return nil
		}
		doc, err = gamelist.Create(systemDir)
		if errors.Is(err, gamelist.ErrAlreadyExists) {
			doc, err = gamelist.Load(systemDir)
		} else if err == nil {
			isNewDoc = true
		}
		if err != nil {
			return fmt.Errorf("prepare gamelist.xml: %w", err)
		}
	} else {
		return fmt.Errorf("inspect gamelist.xml: %w", statErr)
	}

	exactIndex := make(map[string]int, len(doc.Entries))
	foldedIndex := make(map[string]int, len(doc.Entries))
	foldedCount := make(map[string]int, len(doc.Entries))
	for _, entry := range doc.Entries {
		rel, ok := entryRelativePath(systemDir, entry)
		if !ok {
			continue
		}
		exactIndex[rel] = entry.Index
		key := strings.ToLower(rel)
		foldedIndex[key] = entry.Index
		foldedCount[key]++
	}
	lookupEntry := func(relative string) (int, bool) {
		normalized := filepath.ToSlash(path.Clean(strings.ReplaceAll(relative, "\\", "/")))
		if index, ok := exactIndex[normalized]; ok {
			return index, true
		}
		key := strings.ToLower(normalized)
		if foldedCount[key] == 1 {
			return foldedIndex[key], true
		}
		return 0, false
	}

	policy := metadata.UpdatePolicy{Mode: metadata.FillEmptyOnly}
	if len(opts.OverwriteFields) > 0 {
		selected := make(map[string]bool, len(opts.OverwriteFields))
		for _, field := range opts.OverwriteFields {
			selected[field] = true
		}
		policy = metadata.UpdatePolicy{Mode: metadata.OverwriteSelected, Selected: selected}
	}

	var audits []store.ApplyLogEntry
	changes := 0

	for _, rom := range target.roms {
		if err := ctx.Err(); err != nil {
			return err
		}
		entryIndex, found := lookupEntry(rom.RelativePath)
		existingFields := map[string]string{}
		if found {
			for _, field := range doc.Entries[entryIndex].Fields {
				if field.Name.Namespace != doc.Root.Namespace {
					continue
				}
				if _, exists := existingFields[field.Name.Local]; exists {
					continue
				}
				existingFields[field.Name.Local] = field.Value
			}
		}

		incoming := metadata.IncomingFields(*rom.Metadata)
		for _, mediaType := range metadata.MediaTypes {
			delete(incoming, string(mediaType))
		}
		if strings.TrimSpace(incoming["name"]) == "" {
			incoming["name"] = rom.DisplayName
		}

		assets, assetErr := s.repo.ListMediaAssets(ctx, rom.ID)
		if assetErr != nil {
			summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: list media: %v", rom.SystemID, rom.RelativePath, assetErr))
		}
		assetByType := make(map[string]store.MediaAsset, len(assets))
		for _, asset := range assets {
			assetByType[asset.MediaType] = asset
		}
		for _, mediaType := range metadata.MediaTypes {
			asset, ok := assetByType[string(mediaType)]
			if !ok || asset.State != store.MediaDownloaded || asset.CachePath == "" {
				continue
			}
			existingValue := existingFields[string(mediaType)]
			willWrite := !found || existingValue == "" || (policy.Mode == metadata.OverwriteSelected && policy.Selected[string(mediaType)])
			if !willWrite {
				continue
			}
			extension := strings.TrimPrefix(filepath.Ext(asset.CachePath), ".")
			if extension == "" {
				summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: media %s has no extension", rom.SystemID, rom.RelativePath, mediaType))
				continue
			}
			destination, gamelistPath, destErr := media.MediaDestination(systemDir, mediaType, rom.RelativePath, extension)
			if destErr != nil {
				summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: media %s destination: %v", rom.SystemID, rom.RelativePath, mediaType, destErr))
				continue
			}
			data, readErr := s.cache.Read(asset.CachePath)
			if readErr != nil {
				summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: media %s cache read: %v", rom.SystemID, rom.RelativePath, mediaType, readErr))
				continue
			}
			applyResult, applyErr := media.ApplyFile(systemDir, destination, data, media.ApplyOptions{Overwrite: opts.OverwriteMedia})
			if applyErr != nil {
				summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: media %s: %v", rom.SystemID, rom.RelativePath, mediaType, applyErr))
				continue
			}
			if applyResult.Written {
				summary.MediaCopied++
			}
			incoming[string(mediaType)] = gamelistPath
		}

		if found {
			plan := metadata.PlanUpdate(existingFields, incoming, policy)
			for _, change := range plan.Changes {
				switch change.Action {
				case metadata.ActionAdd:
					if err := doc.AddField(entryIndex, change.Field, change.NewValue); err != nil {
						summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: add %s: %v", rom.SystemID, rom.RelativePath, change.Field, err))
						continue
					}
					summary.FieldsAdded++
					changes++
					audits = append(audits, store.ApplyLogEntry{SystemID: rom.SystemID, ROMID: rom.ID, RelativePath: rom.RelativePath, Field: change.Field, Action: string(change.Action), NewValue: change.NewValue})
				case metadata.ActionReplace:
					if err := doc.SetField(entryIndex, change.Field, 0, change.NewValue); err != nil {
						summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: replace %s: %v", rom.SystemID, rom.RelativePath, change.Field, err))
						continue
					}
					summary.FieldsReplaced++
					changes++
					audits = append(audits, store.ApplyLogEntry{SystemID: rom.SystemID, ROMID: rom.ID, RelativePath: rom.RelativePath, Field: change.Field, Action: string(change.Action), OldValue: change.OldValue, NewValue: change.NewValue})
				case metadata.ActionSkipExisting:
					summary.FieldsSkipped++
				case metadata.ActionSkipInvalid:
					summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: skipped invalid value for %s", rom.SystemID, rom.RelativePath, change.Field))
				}
			}
		} else {
			plan := metadata.PlanUpdate(nil, incoming, policy)
			var fields []gamelist.NewField
			for _, change := range plan.Changes {
				if change.Action == metadata.ActionAdd {
					fields = append(fields, gamelist.NewField{Name: change.Field, Value: change.NewValue})
				}
			}
			entryPath := "./" + filepath.ToSlash(rom.RelativePath)
			if _, err := doc.AddEntry(gamelist.NewEntry{Kind: gamelist.EntryGame, Path: entryPath, Fields: fields}); err != nil {
				summary.Issues = append(summary.Issues, fmt.Sprintf("%s/%s: add entry: %v", rom.SystemID, rom.RelativePath, err))
			} else {
				summary.EntriesAdded++
				changes += len(fields) + 1
				audits = append(audits, store.ApplyLogEntry{SystemID: rom.SystemID, ROMID: rom.ID, RelativePath: rom.RelativePath, Field: "path", Action: "add_entry", NewValue: entryPath})
				for _, field := range fields {
					audits = append(audits, store.ApplyLogEntry{SystemID: rom.SystemID, ROMID: rom.ID, RelativePath: rom.RelativePath, Field: field.Name, Action: "add", NewValue: field.Value})
				}
			}
		}
		(*processed)++
		_ = report.Progress(*processed, total, fmt.Sprintf("Applying metadata for %s", systemDirBase(systemDir)))
	}

	if changes == 0 {
		summary.SystemsProcessed++
		return nil
	}

	var result gamelist.SaveResult
	if isNewDoc {
		result, err = doc.SaveNew(ctx, gamelist.SaveOptions{})
	} else {
		result, err = doc.Save(ctx, gamelist.SaveOptions{})
	}
	if err != nil {
		return fmt.Errorf("save gamelist.xml: %w", err)
	}
	summary.SystemsProcessed++
	if result.BackupPath != "" {
		summary.Backups = append(summary.Backups, result.BackupPath)
	}
	for _, warning := range result.Warnings {
		summary.Issues = append(summary.Issues, fmt.Sprintf("%s: warning: %v", target.system.ID, warning))
	}
	for index := range audits {
		audits[index].BackupPath = result.BackupPath
		if err := s.repo.AddApplyLog(ctx, audits[index]); err != nil {
			summary.Issues = append(summary.Issues, fmt.Sprintf("%s: write audit log: %v", target.system.ID, err))
			break
		}
	}
	return nil
}

func systemDirBase(dir string) string {
	return filepath.Base(filepath.Clean(dir))
}

func entryRelativePath(systemDir string, entry gamelist.Entry) (string, bool) {
	switch entry.Path.Status {
	case gamelist.PathRelative:
		raw := strings.ReplaceAll(strings.TrimSpace(entry.Path.Raw), "\\", "/")
		for strings.HasPrefix(raw, "./") {
			raw = raw[2:]
		}
		if raw == "" || raw == "." {
			return "", false
		}
		cleaned := path.Clean(raw)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
			return "", false
		}
		return cleaned, true
	case gamelist.PathAbsoluteInside:
		rel, err := filepath.Rel(systemDir, entry.Path.Resolved)
		if err != nil {
			return "", false
		}
		slash := filepath.ToSlash(rel)
		if slash == "." || slash == ".." || strings.HasPrefix(slash, "../") {
			return "", false
		}
		return slash, true
	default:
		return "", false
	}
}

func absPath(value string) (string, error) {
	absolute, err := filepath.Abs(strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf("library: resolve path: %w", err)
	}
	return absolute, nil
}

// gamelistFieldsForROM returns the existing gamelist fields for one ROM, if a
// matching entry can be located. Read errors are reported as a note rather
// than failing the detail view.
func (s *Service) gamelistFieldsForROM(ctx context.Context, rom store.ROM) (map[string]string, bool, string) {
	system, err := s.repo.GetSystem(ctx, rom.SystemID)
	if err != nil {
		return nil, false, "system record unavailable"
	}
	doc, err := gamelist.Load(system.Path)
	if err != nil {
		if errors.Is(err, gamelist.ErrNotFound) {
			return nil, false, "no gamelist.xml"
		}
		return nil, false, "gamelist.xml could not be read"
	}
	for _, entry := range doc.Entries {
		rel, ok := entryRelativePath(system.Path, entry)
		if !ok || rel != filepath.ToSlash(rom.RelativePath) {
			continue
		}
		fields := map[string]string{}
		for _, field := range entry.Fields {
			if field.Name.Namespace != doc.Root.Namespace {
				continue
			}
			if _, exists := fields[field.Name.Local]; !exists {
				fields[field.Name.Local] = field.Value
			}
		}
		return fields, true, ""
	}
	return nil, false, "not listed in gamelist.xml"
}
