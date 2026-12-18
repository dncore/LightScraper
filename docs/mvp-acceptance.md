# LightScraper MVP Acceptance & Release Readiness (LS-T011)

**Tested baseline commit:** `c46f02a` (`main`, tag `v0.1.0`)  
**Validation branch:** `feat/ls-t011-acceptance`  
**Validation date:** 2026-12-18  
**Toolchain:** Go 1.27.1, Node.js 24.13.0, npm 11.6.2, Wails v2.17.1  
**Sanitized test environment:** macOS 27.0, arm64 (Apple M4); temporary data/ROM directories; local mock HTTP servers for provider and media tests; synthetic ROM names only.

All paths in this document use placeholders (`<ROM_ROOT>`, `<USER_HOME>`, `<HOST>`, `<TEMP_DATA_DIR>`) instead of real local values. No credentials, personal paths, hostnames, or real library data appear in this repository or its reports.

## 1. Scope and outcome

This pass validated the existing v0.1.0 implementation as an integrated desktop application. It added **no product features, no providers, no hashing, and no architectural refactors**. No product code defects blocking the acceptance scenarios were found; changes are limited to tests, benchmarks, and documentation.

Outcome summary:

- **Automated verification:** 253 Go tests (incl. 4 fuzz targets) + 28 frontend Vitest tests, Go race/vet/gofmt clean, fuzz smoke pass.
- **End-to-end synthetic workflow:** PASS — scan → mock scrape (auto + manual review) → media download → non-destructive apply → restart → rescan → repeated apply → ROM immutability.
- **Data safety:** PASS — ROM/`_info.txt` content, mode and mtime unchanged; existing gamelist fields, custom attributes, unknown nodes and unrelated entries preserved; invalid gamelist untouched; backups and audit rows verified.
- **Task lifecycle:** PASS — restart resumes interrupted work without duplicate rows; cancellation leaves consistent state; failed tasks can be retried cleanly; shutdown never records false success.
- **Provider:** Mock provider + local HTTP-server tests PASS; credential redaction verified end-to-end with sentinel secrets. **Live ScreenScraper verification: NOT RUN / BLOCKED** (no authorized local credentials; not requested).
- **Platforms:** CI builds and native automated tests pass on Linux amd64, macOS arm64, Windows amd64. **macOS arm64 GUI launch smoke test: PASS** (local build and extracted v0.1.0 release app). **Linux amd64 GUI launch: NOT RUN** (no GUI session). **Windows amd64 GUI launch: NOT RUN** (no Windows host).
- **Performance baseline:** measured for 1k / 10k / 50k synthetic datasets (scanner, persistence, matcher, gamelist parser); no pass/fail thresholds invented.
- **Release artifacts:** v0.1.0 archives inspected: correct platform/arch naming and binary formats, expected contents only, no databases/logs/env files/secret sentinels.

## 2. Feature-to-test traceability matrix

| Capability | Implementation | Automated evidence | Status |
| --- | --- | --- | --- |
| Batocera ROM scanning (`_info.txt`, hidden, bios, symlinks, `DT_UNKNOWN`, cancellation) | `internal/library/scanner` (`Scan`) | `scanner_test.go`, `info_test.go`, `scanner_unix_test.go` (32 tests + fixtures), `TestServiceScanIsReadOnly`, `TestRescanHandlesChangesAndPartialSystemFailures` in `internal/library/service/acceptance_test.go` | PASS |
| Scan persistence & rescan reconciliation | `internal/library/store` (`ReplaceScan`), `migrations/0002_library.sql` | `store_test.go` (`TestReplaceScanPreservesStateAndMarksMissing`, filters/pagination, settings, media, audit log); `TestRescanPreservesMatchesAndRemovesMissing`, `TestRescanHandlesChangesAndPartialSystemFailures` | PASS |
| Metadata model, filename parsing, normalization, matching thresholds, update planning | `internal/library/metadata` | `parse_test.go`, `match_test.go`, `plan_test.go`, `fuzz_test.go` (16 tests + fuzz) | PASS |
| Mock provider | `internal/provider/mock` | `mock_test.go` (search/alias/system filter/fetch clone/cancel/stats) | PASS |
| ScreenScraper provider (search/fetch, retries, rate limit, `Retry-After`, HTTP errors, timeouts, redaction) | `internal/provider/screenscraper` | `client_test.go` (23+ tests incl. `TestHTTPTimeoutIsClassifiedAndRedacted`, `TestRetryAfterHeaderHonoredAndExhaustion`, `TestStringNeverExposesSecrets`), `map_test.go`, `testdata` | PASS (mock HTTP only) |
| Credential redaction | `internal/redact`, `screenscraper` formatting/errors, env-only config | `internal/redact/redact_test.go`; `TestCredentialRedactionEndToEnd` (sentinel secrets absent from task error, logs, DB, API JSON); `TestStringNeverExposesSecrets` | PASS |
| Media download validation, SSRF guards, redirect revalidation, limits, retry | `internal/media` (`Downloader`) | `downloader_test.go` (incl. `TestDownloadRedirectTargetsAreRevalidated`, `TestDownloadInterruptedMidStreamDoesNotReturnData`, `TestDownloadErrorsDoNotLeakURLSecrets`, IP policy, size limits, Retry-After) | PASS |
| Media cache, image validation/resize, safe apply | `internal/media` (`Cache`, `FitWithin`, `MediaDestination`, `ApplyFile`) | `cache_test.go`, `image_test.go`, `apply_test.go` (safe paths, symlinks, conflicts, overwrite opt-in) | PASS |
| Gamelist parse/edit/marshal unknown preservation | `internal/library/gamelist` | `gamelist_test.go`, `fuzz_test.go` (95 tests + fuzz, fixtures with provenance) | PASS |
| Gamelist safe save, backups, atomic create (`SaveNew`), concurrency/stale/faults | `internal/library/gamelist` | `save_test.go`, `save_fault_test.go`, `entries_test.go` | PASS |
| Gamelist non-destructive apply + audit + idempotency | `internal/library/service` (`apply.go`) | `TestEndToEndMVPAcceptance`, `TestApplyPreservesExistingGamelistAndPolicy`, `TestApplyCorruptGamelistDoesNotOverwriteOrBlockOtherSystems`, `TestMetadataDoesNotOverwriteExistingValues`, `TestApplyMediaConflictSkipsField` | PASS |
| Persistent task queue (queued/running/recovery/cancel/items/progress) | `internal/tasks`, `internal/library/service` | `tasks_test.go` (8 tests incl. graceful stop/resume, crash recovery, cancel, concurrent workers); `TestAppStartupRecoversInterruptedPersistentTask`; `TestCancelledScrapeLeavesConsistentLibraryAndRetrySucceeds`; `TestGracefulShutdownMarksInterruptedAndRestartResumesWithoutDuplicates`; `TestFailedScrapeRetryDoesNotDuplicatePersistedRecords` | PASS |
| Library health analysis | `internal/library/health` | `health_test.go` (healthy library, problem detection matrix, truncation, malformed/empty/symlink gamelist) | PASS |
| Desktop app bindings, events, workflow | `internal/app`, `internal/library/service` | `app_test.go` (`TestLibraryWorkflowThroughAppBindings`, startup recovery, heartbeat, ping, env validation) | PASS |
| Frontend views & interactions | `frontend/src` | Vitest: `App.test.tsx`, `LibraryView.test.tsx`, `ReviewView.test.tsx`, `HealthView.test.tsx`, `ActivityView.test.tsx`, `SettingsView.test.tsx`, `format.test.ts` (28 tests) | PASS |
| Docs & release workflow | `README.md`, `docs/*`, `.github/workflows/*` | `ci.yml` 5/5 jobs; `release.yml` v0.1.0 4/4 jobs; artifact inspection below | PASS |

## 3. Automated test commands and results (2026-12-18)

Run from the repository root unless noted:

```bash
# Backend
go test -tags webkit2_41 -count=1 ./...          # PASS (16 packages, 253 tests incl. fuzz seeds)
go test -race -tags webkit2_41 -count=1 ./...    # PASS
go vet -tags webkit2_41 ./...                    # PASS (no output)
test -z "$(gofmt -l main.go internal)"           # PASS (clean)

# Frontend
npm --prefix frontend run typecheck              # PASS (tsc --noEmit)
npm --prefix frontend test                       # PASS (7 files, 28 tests)
npm --prefix frontend run format:check           # PASS (Prettier clean)
npm --prefix frontend run build                  # PASS (Vite build)

# Supplemental fuzz smoke (not CI-gated)
go test -run=^$ -fuzz=FuzzParseMarshalNoEdit -fuzztime=2s ./internal/library/gamelist   # PASS
go test -run=^$ -fuzz=FuzzSetFieldBoundary -fuzztime=2s ./internal/library/gamelist     # PASS
go test -run=^$ -fuzz=FuzzParseROMName -fuzztime=2s ./internal/library/metadata         # PASS
go test -run=^$ -fuzz=FuzzMatchScoreBounds -fuzztime=2s ./internal/library/metadata     # PASS
```

New coverage added by LS-T011:

- `internal/library/service/acceptance_test.go`
  - `TestEndToEndMVPAcceptance` — Phase C scenario (10 steps).
  - `TestApplyCorruptGamelistDoesNotOverwriteOrBlockOtherSystems`
  - `TestRescanHandlesChangesAndPartialSystemFailures`
  - `TestServiceScanIsReadOnly`
  - `TestMetadataDoesNotOverwriteExistingValues`
- `internal/library/service/restart_test.go`
  - `TestCancelledScrapeLeavesConsistentLibraryAndRetrySucceeds`
  - `TestGracefulShutdownMarksInterruptedAndRestartResumesWithoutDuplicates`
  - `TestFailedScrapeRetryDoesNotDuplicatePersistedRecords`
- `internal/library/service/redaction_test.go`
  - `TestCredentialRedactionEndToEnd`
- `internal/app/app_test.go`
  - `TestAppStartupRecoversInterruptedPersistentTask`
- `internal/provider/screenscraper/client_test.go`
  - `TestHTTPTimeoutIsClassifiedAndRedacted`
- `internal/media/downloader_test.go`
  - `TestDownloadRedirectTargetsAreRevalidated`
  - `TestDownloadInterruptedMidStreamDoesNotReturnData`
- Benchmarks:
  - `internal/library/scanner/bench_test.go` — `BenchmarkScanDataset` (1k/10k/50k)
  - `internal/library/store/bench_test.go` — `BenchmarkReplaceScanDataset` (1k/10k/50k), `BenchmarkListROMsPage`
  - `internal/library/metadata/bench_test.go` — `BenchmarkMatchWorkload` (1k/10k/50k)
  - `internal/library/gamelist/bench_test.go` — `BenchmarkGamelistDataset` (1k/10k/50k)

Cross-platform coverage: the CI desktop-build jobs run `internal/config`, `internal/database`, `internal/library/...`, `internal/logging`, `internal/media`, `internal/provider/...`, `internal/redact`, and `internal/tasks` natively on Linux, macOS and Windows. The `internal/app` binding tests require the Wails CGO/tag stack and are covered locally and in the Linux backend job.

## 4. End-to-end MVP acceptance scenario (Phase C)

`TestEndToEndMVPAcceptance` (in `internal/library/service/acceptance_test.go`) exercises the complete workflow without network or real ROM data:

1. Temp synthetic library: `nes` (3 ROMs), `snes` (1 ROM), valid `_info.txt` files, plus a pre-existing user `nes/gamelist.xml` containing custom values, a custom attribute, an unknown node and an unrelated orphan entry. Snapshot every file (SHA-256, mode, size, mtime).
2. Scan with the service; verify 2 systems / 4 ROMs.
3. Scrape using the Mock provider through a local HTTP media server; verify automatic match, ambiguous candidates and no-match statuses.
4. Manual review decision: `ResolveMatch` selects a candidate for the ambiguous ROM; verify `manual` state. (Reject flow covered by `TestManualResolveAndReject`.)
5. Media downloaded, validated and stored in the content-addressed cache.
6. Apply with default `FillEmptyOnly` policy: existing user name/desc, custom attribute, unknown node and orphan entry survive; missing fields are added; media files are copied into `images/` and referenced by relative `./images/...` paths; a backup equals the pre-apply gamelist by bytes; `snes/gamelist.xml` is created safely.
7. Shut down the task worker and close SQLite; reopen the database and construct a fresh task manager/service (simulated app restart).
8. Rescan from the new instance: ROM IDs are stable, no duplicate rows, no matches/media lost, and the gamelist is unchanged by the rescan.
9. Repeat apply: zero entries/fields/media added, no new backup, gamelist bytes and metadata untouched.
10. Verify every ROM, `_info.txt` and media/config file: SHA-256, size, mode and mtime unchanged (only gamelist/media outputs allowed to change).

**Expected invariants verified:** stable ROM IDs across rescan; single gamelist entry per ROM path; user data and unknown XML preserved; backups byte-identical to the original; no duplicate media rows; repeat apply is a true no-op; synthetic ROMs remain immutable.

## 5. Manual GUI smoke-test procedure (safe, synthetic-only)

Use only synthetic files and a disposable data directory. Never point LightScraper at a real library for smoke testing unless working on an approved copy.

1. Create a synthetic ROM root `<ROM_ROOT>` with `nes/_info.txt` containing `ROM files extensions accepted: ".nes .zip"` and two small dummy `.nes` files with obvious test names (e.g. `DemoQuest (USA).nes`).
2. Build/launch with an isolated data directory:
   ```bash
   wails build -clean
   LIGHTSCRAPER_DATA_DIR="<TEMP_DATA_DIR>" ./build/bin/LightScraper.app/Contents/MacOS/lightscraper
   # Linux: ./build/bin/lightscraper ; Windows: build\bin\lightscraper.exe
   ```
3. Verify first-run startup: window renders **Backend connected** and `schema v2`; `<TEMP_DATA_DIR>/lightscraper.db` exists with tables `systems`, `roms`, `media_assets`, `apply_log`, `tasks`, `task_items`, `settings`.
4. In **Library**: click **Browse…**, select `<ROM_ROOT>` via the native directory picker. Confirm the field shows the selected path.
5. Click **Scan library**. Confirm the task banner/Activity shows completion, the system list shows `nes` with 2 ROMs, and the ROM table lists both entries. Click a ROM name and confirm the detail panel shows size/status/gamelist state.
6. Navigate **Review → Health → Activity → Settings** and confirm each view renders:
   - Review: queue filter and empty state or candidates list;
   - Health: severity counts and findings (for a fresh library, `gamelist_missing` / `metadata_missing` info items are expected);
   - Activity: `Library scan` completed task and empty apply log;
   - Settings: version/commit/schema/runtime/heartbeat and provider status (*Not configured* without credentials, env var names only — no secret values).
7. Close the window (or press Ctrl+C in the terminal). Confirm logs show `application stopped` and the process exits cleanly.
8. Optional live-provider check: if authorized local credentials are already configured through the documented environment variables, run Scrape on a synthetic library; do not paste credentials or account identifiers into issues/logs. Otherwise leave live verification as **NOT RUN**.

## 6. Platform evidence matrix

| Platform | CI build | Native automated tests | Packaged GUI launch smoke |
| --- | --- | --- | --- |
| Linux amd64 | PASS — CI release run 50211342421 and CI run 50210976936 | PASS — CI backend job + native cross-platform Go tests in Linux build job | **NOT RUN** — no display/GUI session in validation environment |
| macOS arm64 | PASS — CI release run 50211342421; local `wails build -clean` PASS | PASS — local `go test`/`-race` and CI macOS runner cross-platform Go tests | **PASS** — local build app and extracted v0.1.0 `.app`: first-run startup, DB schema v2 created, `Browse…` native folder picker selected synthetic ROM root, scan produced 1 system / 2 ROMs, ROM detail opened, Review/Health/Activity/Settings navigated, window close logged `application stopped`; extracted release app UI loaded and Ctrl+C shutdown logged `application stopped` |
| Windows amd64 | PASS — CI release run 50211342421 and CI run 50210976936 | PASS — CI Windows job runs native Go tests for config/database/library/media/provider/redact/tasks | **NOT RUN** — no Windows host available |

MACOS GUI details (sanitized): macOS 27.0 arm64; UI interacted via accessibility automation against the packaged app; synthetic temp library; isolated `LIGHTSCRAPER_DATA_DIR`; no screenshots or personal paths retained.

### Release artifact inspection (v0.1.0)

Downloaded from GitHub release `v0.1.0` (built from `c46f02a`):

| Asset | Size | Contents / format | SHA-256 |
| --- | --- | --- | --- |
| `lightscraper-v0.1.0-linux-amd64.tar.gz` | ~6.5 MB | `lightscraper` — ELF 64-bit x86-64 executable | `856c0117458492a666a0bcb424e19f177b997f2b28f48454fdfbe7a712ce1543` |
| `lightscraper-v0.1.0-macos-arm64.zip` | ~6.2 MB | `LightScraper.app` (Mach-O arm64 binary, icon, Info.plist `0.1.0`, code signature metadata) | `339e5078d5881b61adb37f12874ac188ef5e559b2f101f39e578cee67c41119a` |
| `lightscraper-v0.1.0-windows-amd64.zip` | ~6.9 MB | `lightscraper.exe` — PE32+ GUI x86-64 executable | `1da970064451588a8b34d5c376344635693b345311111f2a2af78283ba220408` |

Archive inspection found no `.db`, `.db-wal`, `.log`, `.env`, `.bak`, `.tmp`, or test fixture files; binary scan for test sentinels found none. Naming matches platform/architecture. Release limitations: no code signing/notarization, installers, package managers, or auto-update (as documented). macOS `.app` is ad-hoc signed by Wails; first launch from a downloaded zip may require the standard Gatekeeper bypass on another machine.

## 7. Performance baseline (Phase E)

Environment (sanitized): macOS 27.0, arm64, Apple M4 (10 logical CPUs), Go 1.27.1. Single local machine run; results are indicative only. **No acceptance thresholds are defined**; these numbers are a baseline for spotting regressions.

Datasets are generated in-memory/temporary directories by the benchmark setup functions (10 synthetic systems × evenly distributed `Game NNNNN (USA).nes` entries; no real ROMs). Run with `-benchtime=3x -benchmem`:

```bash
go test -run=^$ -bench=BenchmarkScanDataset -benchtime=3x -benchmem ./internal/library/scanner
go test -run=^$ -bench='BenchmarkReplaceScanDataset|BenchmarkListROMsPage' -benchtime=3x -benchmem ./internal/library/store
go test -run=^$ -bench=BenchmarkMatchWorkload -benchtime=3x -benchmem ./internal/library/metadata
go test -run=^$ -bench=BenchmarkGamelistDataset -benchtime=3x -benchmem ./internal/library/gamelist
```

| Workload | Dataset | Time/op | Memory/op | Allocs/op |
| --- | --- | --- | --- | --- |
| Scanner `Scan` (10 systems, temp files) | 1,000 ROMs | 3.17 ms | 1.72 MB | 6,511 |
| Scanner `Scan` | 10,000 ROMs | 30.65 ms | 9.75 MB | 60,572 |
| Scanner `Scan` | 50,000 ROMs | 175.60 ms | 61.62 MB | 300,672 |
| Persistence `ReplaceScan` (SQLite tx) | 1,000 ROMs | 22.54 ms | 814 KB | 19,276 |
| Persistence `ReplaceScan` | 10,000 ROMs | 194.57 ms | 8.02 MB | 190,311 |
| Persistence `ReplaceScan` | 50,000 ROMs | 965.25 ms | 40.02 MB | 950,314 |
| Persistence `ListROMsPage` (limit 100, offset 5000) | 10,000 stored ROMs | 8.21 ms | 194 KB | 2,186 |
| Metadata `Match` (30 candidates/query, 1 auto match each) | 1,000 queries | 45.59 ms | 29.00 MB | 293,059 |
| Metadata `Match` | 10,000 queries | 331.78 ms | 291.96 MB | 2,931,312 |
| Metadata `Match` | 50,000 queries | 1,655.10 ms | 1,448.05 MB | 14,652,794 |
| Gamelist `Parse` (source-span index) | 1,000 entries | 8.21 ms (33.96 MB/s) | 11.86 MB | 119,077 |
| Gamelist `Parse` | 10,000 entries | 69.96 ms (40.13 MB/s) | 123.09 MB | 1,190,108 |
| Gamelist `Parse` | 50,000 entries | 361.57 ms (39.41 MB/s) | 624.68 MB | 5,950,134 |

Observations (not blockers): scanning and persistence scale near-linearly to 50k entries in under a second on this machine. Matching cost is dominated by normalized-title/Levenshtein work per candidate (roughly 33 µs/query with 30 candidates). Gamelist parsing allocates transiently (~625 MB for a 50k-entry document) because every entry/field is materialized as a view; a streaming or pooled representation is a reasonable future optimization if very large `gamelist.xml` files become common. No speculative optimization was performed in this task.

## 8. Known limitations and release blockers

**Blockers for the documented v0.1.0 scope:** none identified. The following environment-dependent checks are explicitly **NOT RUN** and remain release limitations, not failures:

- **Live ScreenScraper API/account compatibility — NOT RUN / BLOCKED:** no authorized local credentials were available/used; the client is verified only against local mock HTTP responses (status codes, JSON shapes, timeouts, retries, rate limits, redaction). Live account quotas and real-world payload variations are unverified.
- **Linux amd64 and Windows amd64 GUI launch — NOT RUN:** no GUI/Windows hosts available; only CI build and native automated tests are evidenced. Cross-compiling is not treated as a GUI launch test.
- **Real Batocera library / real `gamelist.xml` compatibility:** all automated tests use synthetic fixtures or minimal documented Batocera-published samples; no live Batocera device or user library was touched.
- **No code signing/notarization, installers, package-manager distribution, or auto-update.** macOS builds are ad-hoc signed; Windows builds are unsigned.
- Known product limitations (unchanged from v0.1): filename-based matching only (no ROM CRC/MD5 hashing); sequential scrape tasks with conservative default rate limit (1 req/s); optimistic gamelist concurrency without cross-process locking; macOS/Windows directory fsync and Windows ACL/owner metadata limitations; image handling limited to PNG/JPEG/GIF validation and PNG/JPEG box-filter downscale; no WebP/AVIF/video transcoding.

Follow-up recommendations (not implemented; not blocking):

- Fix indentation style of fields added via `gamelist.AddField` (inserted fields currently inherit the closing-tag indent rather than the child-field indent; XML remains valid and preservation invariants hold).
- Consider streaming/pooled gamelist parsing if 50k-entry gamelist memory use becomes a practical concern (see baseline above).
- Add real-provider integration tests gated behind explicit opt-in credentials, and manual GUI smoke runs on Windows/Linux before announcing full three-platform runtime support.
- Consider optional ROM hashing and `gamenet`-style enhancements only as a separately approved feature task.

## 9. Release checklist

- [x] Feature-to-test traceability matrix complete (`docs/mvp-acceptance.md` §2).
- [x] Go tests, race detector, vet, gofmt clean.
- [x] Frontend typecheck, Vitest, Prettier, build pass.
- [x] End-to-end synthetic scenario passes (scan → scrape → manual review → media → apply → restart → rescan → repeat apply → ROM immutability).
- [x] Data-safety tests: ROM/config immutability, user gamelist preservation, corrupt gamelist untouched, backups/audit verified, media conflicts safe.
- [x] Credential redaction verified with sentinel secrets across logs, errors, DB and API views.
- [x] Task cancellation/restart/retry verified without duplicate rows or false success.
- [x] Platform matrix distinguishes CI build, native automated tests, and GUI launch.
- [x] v0.1.0 release archives inspected (names, formats, contents, no dev data/secrets).
- [x] Performance baselines reproducible with documented commands (1k/10k/50k).
- [x] Live ScreenScraper, Linux GUI, Windows GUI explicitly marked NOT RUN with reasons.
- [ ] Manual GUI smoke on Linux and Windows before claiming full three-platform runtime validation (external environment required).
- [ ] Real live-provider run with user-supplied authorized credentials (external environment required).
