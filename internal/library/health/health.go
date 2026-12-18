// Package health analyzes a scanned library for problems the user can act on:
// missing or invalid gamelist.xml files, orphan entries, missing ROMs or media,
// unscraped or ambiguous metadata, and failed downloads. It performs only
// read-only filesystem checks and never follows paths outside a system folder.
package health

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dncore/lightscraper/internal/library/gamelist"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
)

// Severity classifies health findings.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Issue is one health finding.
type Issue struct {
	Code         string   `json:"code"`
	Severity     Severity `json:"severity"`
	SystemID     string   `json:"systemId,omitempty"`
	ROMID        int64    `json:"romId,omitempty"`
	RelativePath string   `json:"relativePath,omitempty"`
	Path         string   `json:"path,omitempty"`
	Message      string   `json:"message"`
}

// Report is the deterministic result of Analyze.
type Report struct {
	GeneratedAt string         `json:"generatedAt"`
	Systems     int            `json:"systems"`
	ROMs        int            `json:"roms"`
	TotalIssues int            `json:"totalIssues"`
	Truncated   bool           `json:"truncated"`
	Counts      map[string]int `json:"counts"`
	Issues      []Issue        `json:"issues"`
}

// Options configures Analyze.
type Options struct {
	Repo      *store.Repository
	Cache     *media.Cache
	Now       func() time.Time
	MaxIssues int // zero => 500
}

// Analyze builds a health report for the current library state.
func Analyze(ctx context.Context, opts Options) (Report, error) {
	if opts.Repo == nil {
		return Report{}, errors.New("health: repository is required")
	}
	if opts.MaxIssues <= 0 {
		opts.MaxIssues = 500
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	report := Report{
		GeneratedAt: now().UTC().Format(time.RFC3339Nano),
		Counts:      map[string]int{"error": 0, "warning": 0, "info": 0},
		Issues:      []Issue{},
	}
	var issues []Issue
	add := func(issue Issue) {
		issues = append(issues, issue)
	}

	systems, err := opts.Repo.ListSystems(ctx, true)
	if err != nil {
		return Report{}, err
	}
	for _, system := range systems {
		if !system.Present {
			add(Issue{Code: "system_removed", Severity: SeverityInfo, SystemID: system.ID, Message: "System directory was not present in the last scan."})
			continue
		}
		report.Systems++
		if err := analyzeSystem(ctx, opts, system, &report, add); err != nil {
			return Report{}, err
		}
	}

	severityRank := map[Severity]int{SeverityError: 0, SeverityWarning: 1, SeverityInfo: 2}
	sort.SliceStable(issues, func(i, j int) bool {
		a, b := issues[i], issues[j]
		if severityRank[a.Severity] != severityRank[b.Severity] {
			return severityRank[a.Severity] < severityRank[b.Severity]
		}
		if a.SystemID != b.SystemID {
			return a.SystemID < b.SystemID
		}
		if a.RelativePath != b.RelativePath {
			return a.RelativePath < b.RelativePath
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
	report.TotalIssues = len(issues)
	for _, issue := range issues {
		report.Counts[string(issue.Severity)]++
	}
	if len(issues) > opts.MaxIssues {
		report.Truncated = true
		issues = issues[:opts.MaxIssues]
	}
	report.Issues = issues
	return report, nil
}

func analyzeSystem(ctx context.Context, opts Options, system store.System, report *Report, add func(Issue)) error {
	info, err := os.Stat(system.Path)
	if err != nil {
		add(Issue{Code: "system_missing", Severity: SeverityError, SystemID: system.ID, Path: system.Path, Message: "System directory is missing or unreadable."})
		return nil
	}
	if !info.IsDir() {
		add(Issue{Code: "system_not_directory", Severity: SeverityError, SystemID: system.ID, Path: system.Path, Message: "System path is not a directory."})
		return nil
	}

	roms, err := allROMs(ctx, opts.Repo, system.ID)
	if err != nil {
		return err
	}
	report.ROMs += len(roms)
	romByPath := make(map[string]store.ROM, len(roms))
	for _, rom := range roms {
		romByPath[filepath.ToSlash(rom.RelativePath)] = rom
	}

	gamelistEntries := map[string]bool{}
	doc, loadErr := gamelist.Load(system.Path)
	switch {
	case loadErr == nil:
		analyzeGamelist(doc, system, romByPath, gamelistEntries, add)
	case errors.Is(loadErr, gamelist.ErrNotFound):
		add(Issue{Code: "gamelist_missing", Severity: SeverityInfo, SystemID: system.ID, Message: "No gamelist.xml exists for this system yet."})
	default:
		code := "gamelist_invalid"
		switch {
		case errors.Is(loadErr, gamelist.ErrSymlink):
			code = "gamelist_symlink"
		case errors.Is(loadErr, gamelist.ErrUnsupportedEncoding):
			code = "gamelist_unsupported_encoding"
		case errors.Is(loadErr, gamelist.ErrEmpty):
			code = "gamelist_empty"
		}
		add(Issue{Code: code, Severity: SeverityError, SystemID: system.ID, Message: "gamelist.xml could not be parsed safely: " + loadErr.Error()})
	}

	for _, rom := range roms {
		romPath := filepath.Join(system.Path, filepath.FromSlash(rom.RelativePath))
		if _, statErr := os.Lstat(romPath); statErr != nil {
			add(Issue{Code: "rom_missing_on_disk", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "ROM file recorded in the library is no longer on disk."})
		}
		if rom.LastError != "" {
			add(Issue{Code: "match_error", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "Last scrape attempt failed: " + rom.LastError})
		}
		switch rom.MatchStatus {
		case "auto", "manual":
		case "ambiguous":
			add(Issue{Code: "match_ambiguous", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "Match needs review before it can be applied."})
		case "rejected":
			add(Issue{Code: "match_rejected", Severity: SeverityInfo, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "Match was rejected by the user."})
		default:
			add(Issue{Code: "metadata_missing", Severity: SeverityInfo, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "No matched metadata yet."})
		}
		if loadErr == nil && !gamelistEntries[filepath.ToSlash(rom.RelativePath)] {
			add(Issue{Code: "rom_not_in_gamelist", Severity: SeverityInfo, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "ROM has no entry in gamelist.xml yet."})
		}
		assets, assetErr := opts.Repo.ListMediaAssets(ctx, rom.ID)
		if assetErr == nil {
			for _, asset := range assets {
				switch asset.State {
				case store.MediaFailed:
					message := "Media download failed."
					if asset.Error != "" {
						message += " " + asset.Error
					}
					add(Issue{Code: "media_failed", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: message})
				case store.MediaDownloaded:
					if opts.Cache != nil {
						full, resolveErr := opts.Cache.Resolve(asset.CachePath)
						if resolveErr != nil {
							add(Issue{Code: "media_cache_invalid", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "Cached media path is invalid."})
						} else if stat, statErr := os.Stat(full); statErr != nil || !stat.Mode().IsRegular() {
							add(Issue{Code: "media_cache_missing", Severity: SeverityWarning, SystemID: system.ID, ROMID: rom.ID, RelativePath: rom.RelativePath, Message: "Cached media file is missing from the media cache."})
						}
					}
				}
			}
		}
	}
	return nil
}

func analyzeGamelist(doc *gamelist.Document, system store.System, romByPath map[string]store.ROM, present map[string]bool, add func(Issue)) {
	pathCounts := map[string]int{}
	for _, entry := range doc.Entries {
		rel, pathOK := lexicalRelative(system.Path, entry.Path.Raw, entry.Path.Status, entry.Path.Resolved)
		if !pathOK {
			add(Issue{Code: "gamelist_path_unsafe", Severity: SeverityWarning, SystemID: system.ID, RelativePath: entry.Path.Raw, Message: "gamelist entry path is outside the system directory or not a supported relative path."})
			continue
		}
		pathCounts[rel]++
		if romByPath != nil {
			if _, exists := romByPath[rel]; !exists && pathCounts[rel] == 1 {
				add(Issue{Code: "gamelist_orphan_entry", Severity: SeverityWarning, SystemID: system.ID, RelativePath: rel, Message: "gamelist entry does not correspond to a scanned ROM."})
			}
		}
		present[rel] = true

		for _, field := range entry.Fields {
			if field.Name.Namespace != doc.Root.Namespace || !isMediaField(field.Name.Local) {
				continue
			}
			value := strings.TrimSpace(field.Value)
			if value == "" || strings.Contains(value, "://") {
				continue
			}
			if !strings.HasPrefix(value, "./") && !strings.HasPrefix(value, ".\\") {
				continue
			}
			mediaRel := strings.TrimPrefix(strings.ReplaceAll(value, "\\", "/"), "./")
			cleaned := path.Clean(mediaRel)
			if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
				add(Issue{Code: "gamelist_media_outside", Severity: SeverityWarning, SystemID: system.ID, RelativePath: rel, Message: "Media path escapes the system directory: " + value})
				continue
			}
			full := filepath.Join(system.Path, filepath.FromSlash(cleaned))
			if checkRel, err := filepath.Rel(system.Path, full); err != nil || strings.HasPrefix(checkRel, "..") {
				add(Issue{Code: "gamelist_media_outside", Severity: SeverityWarning, SystemID: system.ID, RelativePath: rel, Message: "Media path escapes the system directory: " + value})
				continue
			}
			if stat, statErr := os.Stat(full); statErr != nil || !stat.Mode().IsRegular() {
				add(Issue{Code: "gamelist_media_missing", Severity: SeverityWarning, SystemID: system.ID, RelativePath: rel, Message: "Referenced media file does not exist: " + value})
			}
		}
	}
	for rel, count := range pathCounts {
		if count > 1 {
			add(Issue{Code: "gamelist_duplicate_path", Severity: SeverityWarning, SystemID: system.ID, RelativePath: rel, Message: fmt.Sprintf("gamelist.xml contains %d entries for the same ROM path.", count)})
		}
	}
}

func lexicalRelative(systemDir, raw string, status gamelist.PathStatus, resolved string) (string, bool) {
	switch status {
	case gamelist.PathRelative:
		value := strings.TrimSpace(raw)
		if value == "." {
			return "", false
		}
		slash := strings.ReplaceAll(value, "\\", "/")
		for strings.HasPrefix(slash, "./") {
			slash = slash[2:]
		}
		if slash == "" || strings.HasPrefix(slash, "/") {
			return "", false
		}
		cleaned := path.Clean(slash)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
			return "", false
		}
		return cleaned, true
	case gamelist.PathAbsoluteInside:
		rel, err := filepath.Rel(systemDir, resolved)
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

func isMediaField(name string) bool {
	switch name {
	case "image", "thumbnail", "marquee", "video", "fanart", "titleshot", "boxart", "boxback",
		"wheel", "cartridge", "bezel", "map", "manual", "magazine", "mix":
		return true
	}
	return false
}

func allROMs(ctx context.Context, repo *store.Repository, systemID string) ([]store.ROM, error) {
	var all []store.ROM
	for offset := 0; ; offset += 500 {
		page, total, err := repo.ListROMs(ctx, store.ROMFilter{SystemID: systemID, Limit: 500, Offset: offset})
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) == 0 || len(all) >= total {
			break
		}
	}
	return all, nil
}
