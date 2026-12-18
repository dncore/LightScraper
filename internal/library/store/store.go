// Package store is the SQLite repository for the LightScraper library:
// settings, systems, ROMs, metadata matching state, media assets, apply audit
// records, and scan replacement. It never stores provider credentials.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/scanner"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("store: not found")

// Repository wraps the shared SQLite handle.
type Repository struct {
	db *sql.DB
}

// New creates a repository over db.
func New(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// GetSetting returns a setting value and whether it exists.
func (r *Repository) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get setting: %w", err)
	}
	return value, true, nil
}

// SetSetting inserts or updates one setting.
func (r *Repository) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, nowString())
	if err != nil {
		return fmt.Errorf("store: set setting: %w", err)
	}
	return nil
}

// System is one scanned ROM system directory.
type System struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Extensions []string `json:"extensions"`
	ROMCount   int      `json:"romCount"`
	Present    bool     `json:"present"`
	ScannedAt  string   `json:"scannedAt"`
}

// ScanSummary reports the persisted state after ReplaceScan.
type ScanSummary struct {
	Systems        int `json:"systems"`
	ROMs           int `json:"roms"`
	MissingSystems int `json:"missingSystems"`
	MissingROMs    int `json:"missingRoms"`
}

// ReplaceScan atomically reconciles a complete scan result with the database.
// Existing ROM rows keep their IDs and scrape state; unseen systems and ROMs
// are marked present=0 rather than deleted so review state is not destroyed.
func (r *Repository) ReplaceScan(ctx context.Context, result scanner.ScanResult) (ScanSummary, error) {
	if err := ctx.Err(); err != nil {
		return ScanSummary{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return ScanSummary{}, fmt.Errorf("store: begin scan transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := nowString()
	scannedAt := result.FinishedAt.UTC().Format(time.RFC3339Nano)
	if result.FinishedAt.IsZero() {
		scannedAt = now
	}
	if _, err := tx.ExecContext(ctx, "UPDATE systems SET present = 0"); err != nil {
		return ScanSummary{}, fmt.Errorf("store: mark systems: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE roms SET present = 0"); err != nil {
		return ScanSummary{}, fmt.Errorf("store: mark roms: %w", err)
	}

	for _, system := range result.Systems {
		extensionsJSON, err := json.Marshal(system.Extensions)
		if err != nil {
			return ScanSummary{}, fmt.Errorf("store: encode extensions: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO systems (id, path, extensions, rom_count, present, scanned_at)
			 VALUES (?, ?, ?, ?, 1, ?)
			 ON CONFLICT(id) DO UPDATE SET
			   path = excluded.path, extensions = excluded.extensions,
			   rom_count = excluded.rom_count, present = 1, scanned_at = excluded.scanned_at`,
			system.ID, system.Path, string(extensionsJSON), len(system.ROMs), scannedAt); err != nil {
			return ScanSummary{}, fmt.Errorf("store: upsert system: %w", err)
		}
		for _, rom := range system.ROMs {
			modTime := rom.ModTime.UTC().Format(time.RFC3339Nano)
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO roms
				   (system_id, relative_path, name, extension, size_bytes, mod_time, display_name, present, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?)
				 ON CONFLICT(system_id, relative_path) DO UPDATE SET
				   name = excluded.name, extension = excluded.extension,
				   size_bytes = excluded.size_bytes, mod_time = excluded.mod_time,
				   display_name = excluded.display_name, present = 1, updated_at = excluded.updated_at`,
				system.ID, rom.RelativePath, rom.Name, rom.Extension, rom.SizeBytes,
				modTime, rom.DisplayName, now); err != nil {
				return ScanSummary{}, fmt.Errorf("store: upsert rom: %w", err)
			}
		}
	}

	var summary ScanSummary
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM systems WHERE present = 1").Scan(&summary.Systems); err != nil {
		return ScanSummary{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM roms WHERE present = 1").Scan(&summary.ROMs); err != nil {
		return ScanSummary{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM systems WHERE present = 0").Scan(&summary.MissingSystems); err != nil {
		return ScanSummary{}, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM roms WHERE present = 0").Scan(&summary.MissingROMs); err != nil {
		return ScanSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return ScanSummary{}, fmt.Errorf("store: commit scan: %w", err)
	}
	return summary, nil
}

// ListSystems returns systems ordered by ID.
func (r *Repository) ListSystems(ctx context.Context, includeMissing bool) ([]System, error) {
	query := "SELECT id, path, extensions, rom_count, present, scanned_at FROM systems"
	if !includeMissing {
		query += " WHERE present = 1"
	}
	query += " ORDER BY id"
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("store: list systems: %w", err)
	}
	defer rows.Close()
	systems := []System{}
	for rows.Next() {
		var system System
		var extensionsJSON string
		var present int
		if err := rows.Scan(&system.ID, &system.Path, &extensionsJSON, &system.ROMCount, &present, &system.ScannedAt); err != nil {
			return nil, fmt.Errorf("store: scan system: %w", err)
		}
		system.Present = present == 1
		if extensionsJSON != "" {
			if err := json.Unmarshal([]byte(extensionsJSON), &system.Extensions); err != nil {
				return nil, fmt.Errorf("store: decode extensions: %w", err)
			}
		}
		if system.Extensions == nil {
			system.Extensions = []string{}
		}
		systems = append(systems, system)
	}
	return systems, rows.Err()
}

// GetSystem returns one system by ID.
func (r *Repository) GetSystem(ctx context.Context, id string) (System, error) {
	var system System
	var extensionsJSON string
	var present int
	err := r.db.QueryRowContext(ctx,
		"SELECT id, path, extensions, rom_count, present, scanned_at FROM systems WHERE id = ?", id).
		Scan(&system.ID, &system.Path, &extensionsJSON, &system.ROMCount, &present, &system.ScannedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return System{}, ErrNotFound
	}
	if err != nil {
		return System{}, fmt.Errorf("store: get system: %w", err)
	}
	system.Present = present == 1
	if extensionsJSON != "" {
		_ = json.Unmarshal([]byte(extensionsJSON), &system.Extensions)
	}
	if system.Extensions == nil {
		system.Extensions = []string{}
	}
	return system, nil
}

// ROM is one scanned ROM file plus its current metadata matching state.
type ROM struct {
	ID             int64                      `json:"id"`
	SystemID       string                     `json:"systemId"`
	RelativePath   string                     `json:"relativePath"`
	Name           string                     `json:"name"`
	Extension      string                     `json:"extension"`
	SizeBytes      int64                      `json:"sizeBytes"`
	ModTime        string                     `json:"modTime"`
	DisplayName    string                     `json:"displayName"`
	Present        bool                       `json:"present"`
	CRC32          string                     `json:"crc32,omitempty"`
	MD5            string                     `json:"md5,omitempty"`
	Metadata       *metadata.Metadata         `json:"metadata,omitempty"`
	MatchStatus    string                     `json:"matchStatus"`
	MatchScore     float64                    `json:"matchScore"`
	MatchReason    string                     `json:"matchReason,omitempty"`
	ProviderID     string                     `json:"providerId,omitempty"`
	ProviderGameID string                     `json:"providerGameId,omitempty"`
	Candidates     []metadata.ScoredCandidate `json:"candidates,omitempty"`
	ScrapedAt      string                     `json:"scrapedAt,omitempty"`
	LastError      string                     `json:"lastError,omitempty"`
	UpdatedAt      string                     `json:"updatedAt"`
}

// ROMFilter selects a page of ROMs.
type ROMFilter struct {
	SystemID       string `json:"systemId"`
	Search         string `json:"search"`
	MatchStatus    string `json:"matchStatus"`
	IncludeMissing bool   `json:"includeMissing"`
	Limit          int    `json:"limit"`
	Offset         int    `json:"offset"`
}

const romColumns = `id, system_id, relative_path, name, extension, size_bytes, mod_time, display_name,
	present, crc32, md5, metadata_json, match_status, match_score, match_reason,
	provider_id, provider_game_id, candidates_json, scraped_at, last_error, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanROM(scanner rowScanner) (ROM, error) {
	var rom ROM
	var present int
	var metadataJSON, candidatesJSON string
	err := scanner.Scan(
		&rom.ID, &rom.SystemID, &rom.RelativePath, &rom.Name, &rom.Extension,
		&rom.SizeBytes, &rom.ModTime, &rom.DisplayName, &present, &rom.CRC32, &rom.MD5,
		&metadataJSON, &rom.MatchStatus, &rom.MatchScore, &rom.MatchReason,
		&rom.ProviderID, &rom.ProviderGameID, &candidatesJSON, &rom.ScrapedAt,
		&rom.LastError, &rom.UpdatedAt,
	)
	if err != nil {
		return ROM{}, err
	}
	rom.Present = present == 1
	if metadataJSON != "" {
		var meta metadata.Metadata
		if err := json.Unmarshal([]byte(metadataJSON), &meta); err == nil {
			rom.Metadata = &meta
		}
	}
	if candidatesJSON != "" {
		var candidates []metadata.ScoredCandidate
		if err := json.Unmarshal([]byte(candidatesJSON), &candidates); err == nil {
			rom.Candidates = candidates
		}
	}
	return rom, nil
}

func escapeLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

// ListROMs returns a filtered page of ROMs and the total matching count.
func (r *Repository) ListROMs(ctx context.Context, filter ROMFilter) ([]ROM, int, error) {
	where := []string{"1 = 1"}
	args := []any{}
	if filter.SystemID != "" {
		where = append(where, "system_id = ?")
		args = append(args, filter.SystemID)
	}
	if !filter.IncludeMissing {
		where = append(where, "present = 1")
	}
	switch filter.MatchStatus {
	case "":
	case "unscraped":
		where = append(where, "match_status = ''")
	default:
		where = append(where, "match_status = ?")
		args = append(args, filter.MatchStatus)
	}
	if search := strings.ToLower(strings.TrimSpace(filter.Search)); search != "" {
		pattern := "%" + escapeLike(search) + "%"
		where = append(where, `(lower(display_name) LIKE ? ESCAPE '\' OR lower(name) LIKE ? ESCAPE '\' OR lower(relative_path) LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern)
	}
	clause := strings.Join(where, " AND ")

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM roms WHERE "+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count roms: %w", err)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	query := "SELECT " + romColumns + " FROM roms WHERE " + clause + " ORDER BY system_id, relative_path LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: list roms: %w", err)
	}
	defer rows.Close()
	roms := []ROM{}
	for rows.Next() {
		rom, err := scanROM(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("store: scan rom: %w", err)
		}
		roms = append(roms, rom)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return roms, total, nil
}

// GetROM returns one ROM by ID.
func (r *Repository) GetROM(ctx context.Context, id int64) (ROM, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+romColumns+" FROM roms WHERE id = ?", id)
	rom, err := scanROM(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ROM{}, ErrNotFound
	}
	if err != nil {
		return ROM{}, fmt.Errorf("store: get rom: %w", err)
	}
	return rom, nil
}

// ROMMatchUpdate is the metadata/match state persisted after a scrape.
type ROMMatchUpdate struct {
	Metadata       *metadata.Metadata
	MatchStatus    string
	MatchScore     float64
	MatchReason    string
	ProviderID     string
	ProviderGameID string
	Candidates     []metadata.ScoredCandidate
	ScrapedAt      string
	LastError      string
}

// UpdateROMMatch persists scrape result state for one ROM.
func (r *Repository) UpdateROMMatch(ctx context.Context, id int64, update ROMMatchUpdate) error {
	metadataJSON := ""
	if update.Metadata != nil {
		encoded, err := json.Marshal(update.Metadata)
		if err != nil {
			return fmt.Errorf("store: encode metadata: %w", err)
		}
		metadataJSON = string(encoded)
	}
	candidatesJSON := ""
	if len(update.Candidates) > 0 {
		encoded, err := json.Marshal(update.Candidates)
		if err != nil {
			return fmt.Errorf("store: encode candidates: %w", err)
		}
		candidatesJSON = string(encoded)
	}
	result, err := r.db.ExecContext(ctx,
		`UPDATE roms SET metadata_json = ?, match_status = ?, match_score = ?, match_reason = ?,
		 provider_id = ?, provider_game_id = ?, candidates_json = ?, scraped_at = ?,
		 last_error = ?, updated_at = ? WHERE id = ?`,
		metadataJSON, update.MatchStatus, update.MatchScore, update.MatchReason,
		update.ProviderID, update.ProviderGameID, candidatesJSON, update.ScrapedAt,
		update.LastError, nowString(), id)
	if err != nil {
		return fmt.Errorf("store: update rom match: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetROMError records a sanitized scraping error without discarding existing
// metadata state.
func (r *Repository) SetROMError(ctx context.Context, id int64, message string) error {
	result, err := r.db.ExecContext(ctx, "UPDATE roms SET last_error = ?, updated_at = ? WHERE id = ?", message, nowString(), id)
	if err != nil {
		return fmt.Errorf("store: set rom error: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// MediaAsset is one downloaded/cached media resource for a ROM.
type MediaAsset struct {
	ID          int64  `json:"id"`
	ROMID       int64  `json:"romId"`
	MediaType   string `json:"mediaType"`
	SourceURL   string `json:"sourceUrl"`
	CachePath   string `json:"cachePath"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	State       string `json:"state"`
	Error       string `json:"error,omitempty"`
	UpdatedAt   string `json:"updatedAt"`
}

// Media asset states.
const (
	MediaPending    = "pending"
	MediaDownloaded = "downloaded"
	MediaFailed     = "failed"
	MediaSkipped    = "skipped"
)

// UpsertMediaAsset inserts or updates one media asset row.
func (r *Repository) UpsertMediaAsset(ctx context.Context, asset MediaAsset) (int64, error) {
	now := nowString()
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO media_assets
		   (rom_id, media_type, source_url, cache_path, sha256, content_type, size_bytes, width, height, state, error, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(rom_id, media_type) DO UPDATE SET
		   source_url = excluded.source_url, cache_path = excluded.cache_path, sha256 = excluded.sha256,
		   content_type = excluded.content_type, size_bytes = excluded.size_bytes, width = excluded.width,
		   height = excluded.height, state = excluded.state, error = excluded.error, updated_at = excluded.updated_at`,
		asset.ROMID, asset.MediaType, asset.SourceURL, asset.CachePath, asset.SHA256,
		asset.ContentType, asset.SizeBytes, asset.Width, asset.Height, asset.State, asset.Error, now)
	if err != nil {
		return 0, fmt.Errorf("store: upsert media asset: %w", err)
	}
	var id int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT id FROM media_assets WHERE rom_id = ? AND media_type = ?", asset.ROMID, asset.MediaType).Scan(&id); err != nil {
		return 0, fmt.Errorf("store: read media asset id: %w", err)
	}
	return id, nil
}

// ListMediaAssets returns all media assets for one ROM.
func (r *Repository) ListMediaAssets(ctx context.Context, romID int64) ([]MediaAsset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, rom_id, media_type, source_url, cache_path, sha256, content_type, size_bytes,
		        width, height, state, error, updated_at
		 FROM media_assets WHERE rom_id = ? ORDER BY media_type`, romID)
	if err != nil {
		return nil, fmt.Errorf("store: list media assets: %w", err)
	}
	defer rows.Close()
	assets := []MediaAsset{}
	for rows.Next() {
		var asset MediaAsset
		if err := rows.Scan(&asset.ID, &asset.ROMID, &asset.MediaType, &asset.SourceURL, &asset.CachePath,
			&asset.SHA256, &asset.ContentType, &asset.SizeBytes, &asset.Width, &asset.Height,
			&asset.State, &asset.Error, &asset.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan media asset: %w", err)
		}
		assets = append(assets, asset)
	}
	return assets, rows.Err()
}

// ListMediaAssetsBySystem returns media assets joined with ROMs for a system.
func (r *Repository) ListMediaAssetsBySystem(ctx context.Context, systemID string) ([]MediaAsset, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT m.id, m.rom_id, m.media_type, m.source_url, m.cache_path, m.sha256, m.content_type, m.size_bytes,
		        m.width, m.height, m.state, m.error, m.updated_at
		 FROM media_assets m JOIN roms r ON r.id = m.rom_id
		 WHERE r.system_id = ? ORDER BY r.relative_path, m.media_type`, systemID)
	if err != nil {
		return nil, fmt.Errorf("store: list system media assets: %w", err)
	}
	defer rows.Close()
	assets := []MediaAsset{}
	for rows.Next() {
		var asset MediaAsset
		if err := rows.Scan(&asset.ID, &asset.ROMID, &asset.MediaType, &asset.SourceURL, &asset.CachePath,
			&asset.SHA256, &asset.ContentType, &asset.SizeBytes, &asset.Width, &asset.Height,
			&asset.State, &asset.Error, &asset.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan media asset: %w", err)
		}
		assets = append(assets, asset)
	}
	return assets, rows.Err()
}

// DeleteMediaAsset removes one media type row for a ROM.
func (r *Repository) DeleteMediaAsset(ctx context.Context, romID int64, mediaType string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM media_assets WHERE rom_id = ? AND media_type = ?", romID, mediaType)
	if err != nil {
		return fmt.Errorf("store: delete media asset: %w", err)
	}
	return nil
}

// ApplyLogEntry records one auditable library change.
type ApplyLogEntry struct {
	ID           int64  `json:"id"`
	SystemID     string `json:"systemId"`
	ROMID        int64  `json:"romId"`
	RelativePath string `json:"relativePath"`
	Field        string `json:"field"`
	Action       string `json:"action"`
	OldValue     string `json:"oldValue,omitempty"`
	NewValue     string `json:"newValue,omitempty"`
	BackupPath   string `json:"backupPath,omitempty"`
	AppliedAt    string `json:"appliedAt"`
}

// AddApplyLog appends an audit record.
func (r *Repository) AddApplyLog(ctx context.Context, entry ApplyLogEntry) error {
	appliedAt := entry.AppliedAt
	if appliedAt == "" {
		appliedAt = nowString()
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO apply_log (system_id, rom_id, relative_path, field, action, old_value, new_value, backup_path, applied_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.SystemID, entry.ROMID, entry.RelativePath, entry.Field, entry.Action,
		entry.OldValue, entry.NewValue, entry.BackupPath, appliedAt)
	if err != nil {
		return fmt.Errorf("store: add apply log: %w", err)
	}
	return nil
}

// ListApplyLog returns the most recent audit entries first.
func (r *Repository) ListApplyLog(ctx context.Context, limit int) ([]ApplyLogEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, system_id, rom_id, relative_path, field, action, old_value, new_value, backup_path, applied_at
		 FROM apply_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list apply log: %w", err)
	}
	defer rows.Close()
	entries := []ApplyLogEntry{}
	for rows.Next() {
		var entry ApplyLogEntry
		if err := rows.Scan(&entry.ID, &entry.SystemID, &entry.ROMID, &entry.RelativePath, &entry.Field,
			&entry.Action, &entry.OldValue, &entry.NewValue, &entry.BackupPath, &entry.AppliedAt); err != nil {
			return nil, fmt.Errorf("store: scan apply log: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
