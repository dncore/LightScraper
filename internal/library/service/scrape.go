package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/tasks"
)

// ScrapeOptions controls a scrape task. Pointer fields distinguish "not set"
// (nil, use the default) from an explicit false.
type ScrapeOptions struct {
	SystemID          string  `json:"systemId,omitempty"`
	SkipMatched       *bool   `json:"skipMatched,omitempty"`
	ProviderID        string  `json:"providerId,omitempty"`
	DownloadMedia     *bool   `json:"downloadMedia,omitempty"`
	MaxImageDimension int     `json:"maxImageDimension,omitempty"`
	ROMIDs            []int64 `json:"romIds,omitempty"`
}

type scrapePayload struct {
	SystemID          string  `json:"systemId,omitempty"`
	SkipMatched       bool    `json:"skipMatched"`
	ProviderID        string  `json:"providerId"`
	DownloadMedia     bool    `json:"downloadMedia"`
	MaxImageDimension int     `json:"maxImageDimension"`
	ROMIDs            []int64 `json:"romIds,omitempty"`
}

// StartScrape validates options and queues a scrape task.
func (s *Service) StartScrape(ctx context.Context, opts ScrapeOptions) (tasks.Task, error) {
	var prov provider.Provider
	providerID := strings.TrimSpace(opts.ProviderID)
	if providerID != "" {
		found, ok := s.providers.Get(providerID)
		if !ok {
			return tasks.Task{}, fmt.Errorf("library: unknown provider %q", providerID)
		}
		if !found.Info().Configured {
			return tasks.Task{}, fmt.Errorf("%w: provider %q is not configured", provider.ErrNotConfigured, providerID)
		}
		providerID = found.Info().ID
		prov = found
	} else {
		found, ok := s.providers.Default()
		if !ok {
			return tasks.Task{}, provider.ErrNotConfigured
		}
		providerID = found.Info().ID
		prov = found
	}

	skipMatched := true
	if opts.SkipMatched != nil {
		skipMatched = *opts.SkipMatched
	}
	downloadMedia := true
	if opts.DownloadMedia != nil {
		downloadMedia = *opts.DownloadMedia
	}
	if opts.MaxImageDimension < 0 || opts.MaxImageDimension > 8192 {
		return tasks.Task{}, errors.New("library: max image dimension must be between 0 and 8192")
	}

	var romIDs []int64
	if len(opts.ROMIDs) > 0 {
		romIDs = append([]int64(nil), opts.ROMIDs...)
	} else {
		roms, err := s.gatherROMs(ctx, opts.SystemID, "", true)
		if err != nil {
			return tasks.Task{}, err
		}
		for _, rom := range roms {
			if skipMatched && romIsMatched(rom) {
				continue
			}
			romIDs = append(romIDs, rom.ID)
		}
	}
	if len(romIDs) == 0 {
		return tasks.Task{}, ErrNothingToScrape
	}
	_ = prov
	payload := scrapePayload{
		SystemID: opts.SystemID, SkipMatched: skipMatched, ProviderID: providerID,
		DownloadMedia: downloadMedia, MaxImageDimension: opts.MaxImageDimension, ROMIDs: romIDs,
	}
	return s.tasks.Enqueue(ctx, TaskScrape, payload)
}

func romIsMatched(rom store.ROM) bool {
	return (rom.MatchStatus == "auto" || rom.MatchStatus == "manual") && rom.Metadata != nil
}

// gatherROMs pages through every present ROM matching the optional filters.
func (s *Service) gatherROMs(ctx context.Context, systemID, matchStatus string, presentOnly bool) ([]store.ROM, error) {
	var all []store.ROM
	for offset := 0; ; offset += 500 {
		page, total, err := s.repo.ListROMs(ctx, store.ROMFilter{
			SystemID: systemID, MatchStatus: matchStatus, IncludeMissing: !presentOnly, Limit: 500, Offset: offset,
		})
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

func (s *Service) runScrapeTask(ctx context.Context, task tasks.Task, report tasks.Reporter) error {
	var payload scrapePayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return fmt.Errorf("library: invalid scrape payload: %w", err)
	}
	prov, ok := s.providers.Get(payload.ProviderID)
	if !ok {
		return fmt.Errorf("library: provider %q not registered", payload.ProviderID)
	}
	if !prov.Info().Configured {
		return provider.ErrNotConfigured
	}

	items := make([]tasks.Item, 0, len(payload.ROMIDs))
	for _, id := range payload.ROMIDs {
		items = append(items, tasks.Item{ROMID: id})
	}
	if err := report.AddItems(items); err != nil {
		return err
	}
	pending, err := report.PendingItems()
	if err != nil {
		return err
	}

	succeeded, failed := 0, 0
	lastFailure := ""
	for _, item := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := report.UpdateItem(item.ROMID, tasks.ItemRunning, ""); err != nil {
			return err
		}
		rom, err := s.repo.GetROM(ctx, item.ROMID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				failed++
				_ = report.UpdateItem(item.ROMID, tasks.ItemFailed, "ROM no longer exists")
				continue
			}
			return err
		}
		processErr := s.processROM(ctx, rom, prov, payload)
		if processErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			message := sanitizeErrorMessage(processErr)
			lastFailure = message
			if isFatalScrapeError(processErr) {
				_ = s.repo.SetROMError(ctx, rom.ID, message)
				return processErr
			}
			failed++
			_ = s.repo.SetROMError(ctx, rom.ID, message)
			if err := report.UpdateItem(item.ROMID, tasks.ItemFailed, message); err != nil {
				return err
			}
			continue
		}
		succeeded++
		if err := report.UpdateItem(item.ROMID, tasks.ItemSucceeded, ""); err != nil {
			return err
		}
	}
	if succeeded == 0 && failed > 0 {
		return fmt.Errorf("library: all %d ROMs failed: %s", failed, lastFailure)
	}
	return nil
}

func isFatalScrapeError(err error) bool {
	for _, fatal := range []error{
		provider.ErrAuth, provider.ErrQuotaExceeded, provider.ErrRateLimited,
		provider.ErrBlocked, provider.ErrNotConfigured,
	} {
		if errors.Is(err, fatal) {
			return true
		}
	}
	return false
}

func sanitizeErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}

func (s *Service) processROM(ctx context.Context, rom store.ROM, prov provider.Provider, payload scrapePayload) error {
	query := metadata.Query{SystemID: rom.SystemID, FileName: rom.Name, Size: rom.SizeBytes}
	candidates, err := prov.Search(ctx, query)
	if err != nil {
		return err
	}
	result := metadata.Match(query, candidates)
	scrapedAt := s.nowString()
	update := store.ROMMatchUpdate{
		ProviderID:  prov.Info().ID,
		MatchScore:  result.Score,
		MatchReason: string(result.Reason),
		ScrapedAt:   scrapedAt,
	}

	switch result.Status {
	case metadata.MatchAuto:
		if result.Best == nil {
			return errors.New("library: auto match without candidate")
		}
		meta, fetchErr := prov.Fetch(ctx, result.Best.Candidate)
		if fetchErr != nil {
			return fetchErr
		}
		meta.ProviderID = prov.Info().ID
		if meta.ProviderGameID == "" {
			meta.ProviderGameID = result.Best.Candidate.GameID
		}
		if err := s.syncMediaAssets(ctx, rom, &meta, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			// Media problems must not discard successfully fetched metadata.
			s.logger.Warn("media sync incomplete", "rom_id", rom.ID, "error", err.Error())
		}
		update.Metadata = &meta
		update.MatchStatus = "auto"
		update.ProviderGameID = result.Best.Candidate.GameID
		update.Candidates = candidateList(result)
	case metadata.MatchAmbiguous:
		update.Metadata = rom.Metadata
		update.MatchStatus = "ambiguous"
		update.Candidates = candidateList(result)
	case metadata.MatchNone:
		update.Metadata = rom.Metadata
		update.MatchStatus = "none"
		update.Candidates = candidateList(result)
	}
	if err := s.repo.UpdateROMMatch(ctx, rom.ID, update); err != nil {
		return err
	}
	return nil
}

func candidateList(result metadata.MatchResult) []metadata.ScoredCandidate {
	var list []metadata.ScoredCandidate
	if result.Best != nil {
		list = append(list, *result.Best)
	}
	list = append(list, result.Alternatives...)
	return list
}

// syncMediaAssets downloads provider media into the cache and persists asset
// state. Individual media failures are recorded on the asset and do not erase
// metadata; stale asset rows for types no longer offered are removed.
func (s *Service) syncMediaAssets(ctx context.Context, rom store.ROM, meta *metadata.Metadata, payload scrapePayload) error {
	existingList, err := s.repo.ListMediaAssets(ctx, rom.ID)
	if err != nil {
		return err
	}
	existing := make(map[string]store.MediaAsset, len(existingList))
	for _, asset := range existingList {
		existing[asset.MediaType] = asset
	}
	offered := make(map[string]bool)
	var firstErr error

	for _, mediaType := range metadata.MediaTypes {
		sourceURL := strings.TrimSpace(meta.Media[mediaType])
		if sourceURL == "" {
			continue
		}
		offered[string(mediaType)] = true
		if existingAsset, ok := existing[string(mediaType)]; ok && existingAsset.State == store.MediaDownloaded {
			if existingAsset.SourceURL == sourceURL && s.cacheEntryExists(existingAsset.CachePath) {
				continue
			}
		}
		if !payload.DownloadMedia {
			if _, err := s.repo.UpsertMediaAsset(ctx, store.MediaAsset{
				ROMID: rom.ID, MediaType: string(mediaType), SourceURL: sourceURL, State: store.MediaPending,
			}); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		download, err := s.downloader.Download(ctx, sourceURL, mediaType)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if _, upsertErr := s.repo.UpsertMediaAsset(ctx, store.MediaAsset{
				ROMID: rom.ID, MediaType: string(mediaType), SourceURL: sourceURL,
				State: store.MediaFailed, Error: sanitizeErrorMessage(err),
			}); upsertErr != nil && firstErr == nil {
				firstErr = upsertErr
			}
			continue
		}
		if media.IsImage(mediaType) && payload.MaxImageDimension > 0 {
			fitted, info, fitErr := media.FitWithin(download.Data, payload.MaxImageDimension)
			if fitErr != nil {
				if _, upsertErr := s.repo.UpsertMediaAsset(ctx, store.MediaAsset{
					ROMID: rom.ID, MediaType: string(mediaType), SourceURL: sourceURL,
					State: store.MediaFailed, Error: sanitizeErrorMessage(fitErr),
				}); upsertErr != nil && firstErr == nil {
					firstErr = upsertErr
				}
				continue
			}
			ext := "jpg"
			if info.Format == "png" || info.Format == "gif" {
				ext = info.Format
			}
			download = media.NewDownload(fitted, "image/"+info.Format, ext, info.Width, info.Height)
		}
		stored, err := s.cache.Put(rom.SystemID, mediaType, download)
		if err != nil {
			if _, upsertErr := s.repo.UpsertMediaAsset(ctx, store.MediaAsset{
				ROMID: rom.ID, MediaType: string(mediaType), SourceURL: sourceURL,
				State: store.MediaFailed, Error: sanitizeErrorMessage(err),
			}); upsertErr != nil && firstErr == nil {
				firstErr = upsertErr
			}
			continue
		}
		if _, err := s.repo.UpsertMediaAsset(ctx, store.MediaAsset{
			ROMID: rom.ID, MediaType: string(mediaType), SourceURL: sourceURL,
			CachePath: stored.RelativePath, SHA256: stored.SHA256, ContentType: stored.ContentType,
			SizeBytes: stored.Size, Width: stored.Width, Height: stored.Height, State: store.MediaDownloaded,
		}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for mediaType := range existing {
		if !offered[mediaType] {
			_ = s.repo.DeleteMediaAsset(ctx, rom.ID, mediaType)
		}
	}
	return firstErr
}

func (s *Service) cacheEntryExists(relative string) bool {
	if relative == "" {
		return false
	}
	full, err := s.cache.Resolve(relative)
	if err != nil {
		return false
	}
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular()
}

// ResolveMatch applies a user-selected candidate to a ROM with the manual
// match status. Media is downloaded with the default options.
func (s *Service) ResolveMatch(ctx context.Context, romID int64, candidateGameID string) (store.ROM, error) {
	rom, err := s.repo.GetROM(ctx, romID)
	if err != nil {
		return store.ROM{}, err
	}
	var prov provider.Provider
	if rom.ProviderID != "" {
		if found, ok := s.providers.Get(rom.ProviderID); ok {
			prov = found
		}
	}
	if prov == nil {
		if found, ok := s.providers.Default(); ok {
			prov = found
		}
	}
	if prov == nil || !prov.Info().Configured {
		return store.ROM{}, provider.ErrNotConfigured
	}
	var chosen *metadata.Candidate
	for index := range rom.Candidates {
		if rom.Candidates[index].Candidate.GameID == candidateGameID {
			candidate := rom.Candidates[index].Candidate
			chosen = &candidate
			break
		}
	}
	if chosen == nil {
		return store.ROM{}, ErrCandidateNotFound
	}
	meta, err := prov.Fetch(ctx, *chosen)
	if err != nil {
		return store.ROM{}, err
	}
	meta.ProviderID = prov.Info().ID
	if meta.ProviderGameID == "" {
		meta.ProviderGameID = chosen.GameID
	}
	payload := scrapePayload{ProviderID: prov.Info().ID, DownloadMedia: true}
	if err := s.syncMediaAssets(ctx, rom, &meta, payload); err != nil {
		s.logger.Warn("manual match media sync incomplete", "rom_id", rom.ID, "error", err.Error())
	}
	update := store.ROMMatchUpdate{
		Metadata: &meta, MatchStatus: "manual", MatchScore: 1,
		MatchReason: "manual_selection", ProviderID: prov.Info().ID,
		ProviderGameID: chosen.GameID, Candidates: rom.Candidates,
		ScrapedAt: s.nowString(), LastError: "",
	}
	if err := s.repo.UpdateROMMatch(ctx, rom.ID, update); err != nil {
		return store.ROM{}, err
	}
	return s.repo.GetROM(ctx, rom.ID)
}

// RejectMatch marks a ROM as rejected so apply skips it. Candidates are kept
// so the user can still pick one later.
func (s *Service) RejectMatch(ctx context.Context, romID int64) (store.ROM, error) {
	rom, err := s.repo.GetROM(ctx, romID)
	if err != nil {
		return store.ROM{}, err
	}
	update := store.ROMMatchUpdate{
		Metadata: nil, MatchStatus: "rejected", MatchScore: 0, MatchReason: "user_rejected",
		ProviderID: rom.ProviderID, Candidates: rom.Candidates, ScrapedAt: s.nowString(),
	}
	if err := s.repo.UpdateROMMatch(ctx, rom.ID, update); err != nil {
		return store.ROM{}, err
	}
	return s.repo.GetROM(ctx, rom.ID)
}
