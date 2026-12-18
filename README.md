# LightScraper

LightScraper is a local-first desktop game library manager for retro game
collectors. It scans a Batocera / EmulationStation `roms/` library, matches ROM
files against a metadata provider, downloads media into a local cache, and
updates `gamelist.xml` non-destructively with backups and an audit log.

The desktop application is built with **Wails v2 + Go + React/TypeScript +
SQLite** as a modular monolith. ROM files are always opened read-only; the app
never moves, renames, deletes, or modifies a ROM.

## Features (v0.1 MVP)

- **Read-only ROM scanner** — discovers Batocera system directories and parses
  `_info.txt` extension rules (stable 43.1 and master formats), skips hidden
  files, symlinks and `bios/`, and reports structured scan issues.
- **Source-preserving gamelist reader/writer** — indexes original XML bytes,
  preserves unknown fields/nodes/attributes/comments/namespaces/order, edits
  only targeted spans, creates new entries/empty gamelists safely, writes via
  same-directory temp file + exclusive backup + atomic replace on Unix, and
  keeps a backup and audit log.
- **Metadata model & deterministic matcher** — parses regions, revisions,
  discs and tags from filenames, scores provider candidates with explainable
  thresholds, and never auto-applies ambiguous matches.
- **Providers** — ScreenScraper WebAPI v2 (credentials from environment only)
  plus an in-memory mock provider used by tests. HTTP timeouts, rate limiting,
  retries, `Retry-After`, quota/auth error classification and credential
  redaction are built in.
- **Media pipeline** — validated image/video/PDF downloads with SSRF
  protection, size limits, content validation, content-addressed cache,
  dependency-free image downscaling and conflict-safe copies into system
  folders.
- **Non-destructive gamelist apply** — fill-empty-fields default policy,
  explicit overwrite selection, media overwrite opt-in, and an SQLite audit
  log. Existing user metadata is never silently overwritten.
- **Persistent task queue** — scan, scrape and apply run as SQLite-backed
  tasks. Completed work survives app restarts; interrupted/running tasks
  resume; progress is reported live to the UI.
- **Review queue** — inspect ambiguous matches, choose a candidate manually or
  reject a match.
- **Library Health** — read-only checks for missing/invalid gamelists, orphan
  entries, missing ROMs/media, unsafe XML paths, failed downloads, unscraped or
  ambiguous metadata.
- **Desktop UI** — Library, Review, Health, Activity and Settings views in a
  single responsive dark interface.

## Stack

| Component | Choice |
| --- | --- |
| Desktop shell | Wails v2.17.1 |
| Backend | Go 1.27.x |
| Frontend | React 19 + TypeScript 5.9 + Vite 7 + Vitest |
| Database | SQLite via `modernc.org/sqlite` (pure Go, no CGO) |
| Logging | Go standard library `log/slog` |
| Tests | Go tests/race/fuzz/benchmarks, Vitest + Testing Library |

## Prerequisites

- Go 1.27+ (module declares `go 1.26.0`; CI uses Go 1.27.x)
- Node.js 22+ (Node 20.19+ also works) and npm
- Pinned Wails CLI:

  ```bash
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
  ```

- Linux: GTK3 + WebKit2GTK 4.1 development headers

  ```bash
  # Arch Linux
  sudo pacman -S --needed base-devel gtk3 webkit2gtk-4.1
  # Ubuntu/Debian
  sudo apt-get install -y build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
  ```

- macOS: Xcode Command Line Tools
- Windows: WebView2 (included with current Windows 10/11)

## Development

```bash
npm ci --prefix frontend
WAILS_DEV_ALLOWED_HOSTS=wails.localhost wails dev
```

`WAILS_DEV_ALLOWED_HOSTS=wails.localhost` is needed by the Wails v2.17.1
development proxy's host check. It has no effect on production builds and must
not be widened to remote hosts. On Windows PowerShell use
`$env:WAILS_DEV_ALLOWED_HOSTS = 'wails.localhost'`.

## Provider configuration

LightScraper never stores provider credentials in the repository, database,
task payloads, or logs. ScreenScraper credentials are read from environment
variables at startup:

```text
LIGHTSCRAPER_SCREENSCRAPER_DEV_ID          # developer ID (required to enable)
LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD    # developer password (required)
LIGHTSCRAPER_SCREENSCRAPER_SOFTNAME        # optional, defaults to LightScraper
LIGHTSCRAPER_SCREENSCRAPER_USER            # optional member account
LIGHTSCRAPER_SCREENSCRAPER_PASSWORD        # optional member password
LIGHTSCRAPER_SCREENSCRAPER_BASE_URL        # optional override (tests/self-host)
```

Without credentials, scanning, review and gamelist editing still work; the UI
shows the provider as *Not configured* and disables scraping. Register your
client with ScreenScraper and review their terms before using the live API.

Local data: default data directory is the platform user config directory plus
`LightScraper` (`~/.config/LightScraper` on Linux,
`~/Library/Application Support/LightScraper` on macOS,
`%AppData%\LightScraper` on Windows). Override with `LIGHTSCRAPER_DATA_DIR`
(for example for portable installs or tests). The data directory contains
`lightscraper.db` and the `media/` cache. Log level is controlled with
`LIGHTSCRAPER_LOG_LEVEL` (`debug`, `info`, `warn`, `error`).

## Workflow in the desktop app

1. **Library** — choose a ROM root (e.g. `/media/share/roms`), run *Scan
   library*. Systems and ROMs are indexed in SQLite; scan issues are listed.
2. **Scrape** — choose the configured provider and options (skip already
   matched ROMs, download media, optional max image dimension), then scrape
   the selected system or the whole library. Progress and cancellation appear
   in the header and Activity view.
3. **Review** — uncertain matches (ambiguous or no match) are listed with
   provider candidates. Pick the right candidate manually or reject the match.
4. **Apply** — write matched metadata to `gamelist.xml`. The default policy
   fills empty fields only. You can explicitly select fields to overwrite,
   opt into overwriting differing media files, and choose whether a missing
   `gamelist.xml` may be created. Every apply is logged.
5. **Health** — inspect errors, warnings and info findings with severity
   filters; refresh after changes.
6. **Activity** — see persistent tasks (including resumed/interrupted ones),
   cancel queued/running work, and review the gamelist apply audit trail.

## Safety and privacy guarantees

- **ROM files are read-only.** Scanning uses `Lstat`/`ReadDir`/`ReadFile` only;
  no code path writes, renames, moves, or deletes ROMs.
- **Non-destructive XML edits.** LightScraper edits original bytes by span
  rather than re-serializing a parsed struct. Unknown fields, unknown nodes,
  attributes, comments, CDATA, namespaces, order and whitespace are preserved.
  Existing non-empty values are protected by the `FillEmptyOnly` default.
- **Safe writes.** Existing gamelist updates use a same-directory temp file,
  fsync, unique exclusive backup, optimistic concurrency checks and `os.Rename`.
  New gamelists are published with an exclusive hard link so an existing file
  can never be overwritten. On failure the original file stays intact; backups
  are never overwritten or automatically deleted.
- **No credential leaks.** Provider passwords are read from environment
  variables only. Error messages never embed raw request URLs or response
  bodies. Provider and client formatting redacts credentials; a dedicated
  `internal/redact` package is unit-tested for URL and text redaction.
- **SSRF-safe media downloads.** Media URLs must be HTTP(S) without user info;
  loopback, private, link-local, multicast and unspecified addresses are
  rejected at dial time (DNS-rebinding resistant), including redirects.
  Downloaded content is size-limited and validated against the expected media
  type before entering the cache.
- **Bounded filesystem writes.** Apply only copies media inside the chosen
  system directory, refuses symlinked destinations/directories, and never writes
  media referenced by untrusted XML paths. Gamelist XML paths are only
  classified lexically and never followed for reads/writes.
- **No secrets or real user data in the repository.** Tests use temporary
  directories, synthetic fixtures, mock providers and localhost HTTP test
  servers with fake credentials.

See `docs/architecture.md`, `docs/privacy.md`, `docs/rom-scanner.md`,
`docs/gamelist-compatibility.md`, `docs/gamelist-write.md`, and
`docs/mvp-acceptance.md` (feature-to-test traceability, platform evidence,
manual smoke procedure, performance baseline and release checklist) for details.

## Repository layout

```text
main.go                         Wails entry point
internal/app/                   Wails bindings, lifecycle, task events
internal/config/                Data dir / log level configuration
internal/database/              SQLite pool, migration runner, migrations
internal/library/scanner/       Read-only Batocera ROM scanner
internal/library/gamelist/      Source-preserving gamelist XML engine
internal/library/metadata/      Canonical metadata, filename parser, matcher, planner
internal/library/store/         SQLite repository for library state
internal/library/health/        Library health analyzer
internal/library/service/       Orchestration: scan, scrape, media, apply, health
internal/media/                 Downloader, cache, image resize, media apply
internal/provider/              Provider interface/registry
internal/provider/mock/         In-memory provider for tests
internal/provider/screenscraper ScreenScraper WebAPI v2 client
internal/redact/                Credential redaction helpers
internal/tasks/                 Persistent SQLite task queue + workers
internal/logging/, version/     Logging and build metadata
frontend/                       React + TypeScript UI, Wails bindings, Vitest tests
build/                          Wails platform metadata
.github/workflows/              CI and tag-driven release workflows
docs/                           Compatibility, scanner, write, architecture, privacy, acceptance docs
```

## Tests and checks

Backend:

```bash
go test -tags webkit2_41 ./...
go test -race -tags webkit2_41 ./...
go vet -tags webkit2_41 ./...
test -z "$(gofmt -l main.go assets_*.go internal)"

# Fuzzing (short runs; CI does not fuzz)
go test -run=^$ -fuzz=FuzzParseMarshalNoEdit -fuzztime=5s ./internal/library/gamelist
go test -run=^$ -fuzz=FuzzSetFieldBoundary -fuzztime=5s ./internal/library/gamelist
go test -run=^$ -fuzz=FuzzParseROMName -fuzztime=5s ./internal/library/metadata
go test -run=^$ -fuzz=FuzzMatchScoreBounds -fuzztime=5s ./internal/library/metadata

# Benchmarks (optional)
go test -run=^$ -bench=. -benchtime=200ms ./internal/library/metadata ./internal/library/gamelist
go test -run=^$ -bench=BenchmarkScanDataset -benchtime=3x -benchmem ./internal/library/scanner
go test -run=^$ -bench='BenchmarkReplaceScanDataset|BenchmarkListROMsPage' -benchtime=3x -benchmem ./internal/library/store
go test -run=^$ -bench=BenchmarkMatchWorkload -benchtime=3x -benchmem ./internal/library/metadata
go test -run=^$ -bench=BenchmarkGamelistDataset -benchtime=3x -benchmem ./internal/library/gamelist
```

Frontend:

```bash
npm --prefix frontend ci
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run format:check
npm --prefix frontend run build
```

Build:

```bash
wails build -clean
```

To stamp version metadata:

```bash
VERSION=0.1.0
COMMIT=$(git rev-parse --short HEAD)
BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
wails build -clean \
  -ldflags "-X github.com/dncore/lightscraper/internal/version.Version=${VERSION} \
            -X github.com/dncore/lightscraper/internal/version.Commit=${COMMIT} \
            -X github.com/dncore/lightscraper/internal/version.BuildDate=${BUILD_DATE}"
```

CI runs on Linux (Go tests/vet/format, frontend typecheck/tests/format/build),
and builds the desktop app on Linux amd64, macOS arm64 and Windows amd64 with
native cross-platform Go tests. Pushing a `v*` tag runs the Release workflow,
building and attaching Linux/macOS/Windows artifacts to a GitHub Release.

## Platform verification status

| Platform | Build | Native automated tests | Packaged GUI launch smoke |
| --- | --- | --- | --- |
| Linux amd64 | Verified in CI (CI + release workflows) | Cross-platform Go tests pass in CI | NOT RUN (no GUI session available in LS-T011); earlier LS-T001 verification was a minimal skeleton launch under Xvfb/X11 |
| macOS arm64 | Built locally and in CI | Go tests/race and frontend Vitest pass locally and in CI | Verified in LS-T011 with synthetic library: native folder picker, scan, views, clean shutdown (local build and extracted v0.1.0 release app) |
| Windows amd64 | Verified in CI | Cross-platform Go tests pass natively in CI | NOT RUN (no Windows host available) |

See `docs/mvp-acceptance.md` for the full platform evidence matrix, live-provider
status (NOT RUN without authorized credentials), and known limitations.

Code signing, notarization, installers and auto-update are not part of v0.1.

## Known limitations (v0.1)

- **Matching is filename-based** (normalized title, aliases, regions and
  platform filtering). ROM hashing (CRC32/MD5) is not performed yet, so
  unusual filenames may need manual review.
- **Scraper tasks are sequential** and respect a conservative default
  provider rate limit (1 request/second). ScreenScraper live behavior depends
  on your registered client credentials and quotas; automated tests cover the
  client against a local mock HTTP server.
- **Concurrency is optimistic, not locked.** Gamelist writes detect concurrent
  modifications and refuse, but a small check-to-rename window and network
  filesystems cannot provide strict cross-process guarantees. No app-level file
  lock is implemented.
- **Windows/macOS directory sync**: directory fsync is best-effort (warning on
  unsupported platforms); Windows uses `os.Rename` (MoveFileEx) semantics and
  does not preserve original ACLs/ownership. `SaveNew` relies on `os.Link` for
  exclusive publication.
- **Image handling** supports JPEG/PNG/GIF validation and box-filter downscale
  for JPEG/PNG; animated GIF resizing is skipped, and there is no WebP/AVIF
  support or transcoding.
- **Media formats**: video downloads validate common containers and image
  fields are decoded; manuals accept PDF or images. HTML error pages are
  rejected.
- **No multi-user/cloud sync, BIOS handling, launch/emulator integration,
  ROM downloads, or plugin runtime.** These are outside the MVP.
- **Frontend tests** cover the React UI logic and bindings via mocks; native
  Wails window behavior is exercised by CI builds, not automated GUI tests.
- The heartbeat event remains as a small liveness demo; real background work
  uses the persistent task queue.

## Project history

- LS-T001: Wails/Go/React/SQLite desktop foundation — ACCEPTED
- LS-T002: read-only Batocera ROM scanner — ACCEPTED
- LS-T003-A/B: source-preserving gamelist core + safe writes — ACCEPTED
- LS-T004: metadata model, filename parser, matcher and update planner
- LS-T005: provider abstraction, redaction, ScreenScraper client + mock provider
- LS-T006: media download/cache/resize/apply
- LS-T007: SQLite library schema/repository, persistent task queue
- LS-T008: desktop library workflow UI + app bindings
- LS-T009: Library Health
- LS-T010: cross-platform tests, benchmarks, docs, v0.1 release
