# LightScraper Architecture (v0.1 MVP)

LightScraper is a modular monolith packaged as a Wails v2 desktop app. The Go
backend owns all filesystem, provider, database, and task behavior; React only
calls the bound `app.App` methods and listens to events.

## Module map

| Package | Responsibility |
| --- | --- |
| `internal/app` | Wails-bound API, lifecycle, event emission (`library:task`, `backend:heartbeat`), native directory picker. |
| `internal/config` | Data directory and log-level resolution from environment/platform defaults. |
| `internal/database` | SQLite connection (single connection, WAL, foreign keys), migration runner and embedded SQL migrations. |
| `internal/library/scanner` | Read-only Batocera `roms/` scanner. Never follows descendant symlinks or writes files. |
| `internal/library/gamelist` | Strict UTF-8 XML parser with source-span index; in-memory SetField/AddField/AddEntry; source-splice Marshal; safe Save and SaveNew. |
| `internal/library/metadata` | Canonical metadata, filename/tag parser, deterministic candidate scoring, non-destructive update planner (`FillEmptyOnly` / `OverwriteSelected`). |
| `internal/library/store` | SQLite repository for settings, systems, ROMs, metadata/match state, media assets, apply audit log, scan replacement. |
| `internal/library/health` | Read-only library health checks producing deterministic severities and issue codes. |
| `internal/library/service` | Application orchestration for scan/scrape/apply tasks, manual resolution, media sync, ROM detail and health. |
| `internal/media` | SSRF-safe HTTP downloader, content validation, content-addressed cache, box-filter image resize, conflict-safe media apply. |
| `internal/provider` | Provider interface, registry, sentinel error taxonomy. |
| `internal/provider/screenscraper` | ScreenScraper WebAPI v2 client (search + game info), rate limiting, retries, Retry-After, credential redaction. |
| `internal/provider/mock` | In-memory deterministic provider used by tests and offline integration tests. |
| `internal/tasks` | SQLite-backed task queue with workers, progress, cancellation, and restart recovery. |
| `internal/redact` | URL/text redaction helpers used to keep credentials out of errors and logs. |

## Persistence schema

Migration `0002_library.sql` adds:

- `settings` — key/value settings (`rom_root`, last scan/apply summaries).
- `systems` — discovered system directories, extensions, ROM count, `present`, `scanned_at`.
- `roms` — scanned ROM metadata plus match state (`match_status`, `match_score`,
  `match_reason`, `provider_id`, `provider_game_id`, canonical metadata JSON,
  candidate JSON, `last_error`). Unique on `(system_id, relative_path)`.
- `media_assets` — per-ROM media state (`pending`/`downloaded`/`failed`),
  cache path, SHA-256, dimensions and error text. Unique on `(rom_id, media_type)`.
- `apply_log` — auditable list of gamelist field/entry changes with
  before/after values and backup path.
- `tasks` / `task_items` — persistent task state and resumable per-ROM items.

Rescans preserve ROM IDs and all match/media state. Systems or ROMs not seen in
the latest complete scan are marked `present = 0` rather than deleted.

## Task lifecycle

Task types: `scan`, `scrape`, `apply`. A task moves through
`queued → running → succeeded | failed | cancelled`, with `interrupted` used
when the app closes during work.

- `Start`: marks leftover `running` tasks and items back to `queued` (crash
  recovery), and `interrupted` tasks back to `queued` (graceful restart).
- Scrape tasks persist one `task_items` row per ROM. Each ROM's metadata and
  media state are written as soon as it completes, so a restart resumes only
  pending items. Fatal provider errors (auth, quota, rate limit exceeded,
  blocked) fail the task; per-ROM errors are recorded on the item and ROM.
- Apply tasks are idempotent: unchanged fields are skipped, and re-running an
  apply produces no rewrite or backup if nothing changed.
- The UI receives `library:task` events with progress updates.

## Scrape pipeline

1. Gather target present ROMs (optionally skip already matched `auto`/`manual`).
2. Provider `Search` using the filename-derived title and mapped system ID.
3. `metadata.Match` scores candidates deterministically:
   - exact normalized title or alias,
   - Levenshtein + token Jaccard similarity with containment bonus,
   - region agreement tie-break (±0.05),
   - platform mismatch penalty (−0.35).
   - `≥ 0.90` with a `≥ 0.05` lead auto-matches; `≥ 0.60` goes to review;
     lower is no-match.
4. Auto matches call provider `Fetch`, download/validate/cache offered media
   (optional max image dimension), and persist metadata/manual candidates.
5. Ambiguous/no-match results store candidates for the Review view; ambiguous
   matches are never applied automatically.

## Apply pipeline

1. Load `<systemDir>/gamelist.xml` (or `Create` a new document if missing and
   allowed). Parse failures stop that system without overwriting the file.
2. Match existing entries by normalized ROM path from `<path>`; existing
   entries are updated in place, new ROMs are appended as new `<game>` entries.
3. Media assets in the cache are copied to `images/`, `videos/`, `manuals/`,
   `maps/` and the gamelist field is set only if the destination is safe; a
   differing existing destination is a conflict unless `OverwriteMedia` is set.
4. Metadata fields are merged using `metadata.PlanUpdate`. Default policy skips
   every existing non-empty field. Values with invalid XML characters are
   skipped and reported.
5. The document is saved atomically (`Save` with backup, or `SaveNew` with
   exclusive hard-link publication). Apply audit rows are inserted only after
   a successful save and include the backup path.

## Media safety

- Only `http`/`https` URLs without userinfo are accepted.
- A custom dialer resolves hosts and rejects loopback/private/link-local/
  multicast/unspecified addresses; redirects are limited and re-validated.
- Response size is capped (default 16 MiB, configurable up to 256 MiB).
- HTML responses are rejected. Images require decodable JPEG/PNG/GIF headers;
  videos require recognized container signatures/MIME; documents accept PDF or
  images.
- Cache writes use temp file + fsync + rename; apply writes refuse symlinked
  directories/destinations and paths outside the system directory.
