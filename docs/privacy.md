# Privacy, Secrets and Desensitization

LightScraper is local-first and designed to keep credentials and user data out
of the repository, logs, and error messages.

## Credentials

- ScreenScraper credentials are read **only** from environment variables at
  startup (`internal/provider/screenscraper/env.go`).
- Credentials are held in unexported client fields and never persisted to
  SQLite, task payloads, gamelist files, settings, or exported views.
- `screenscraper.Client` and `Config` implement `String`/`GoString` so accidental
  `%v`/`%#v` formatting cannot reveal secrets.
- HTTP errors are converted to fixed sentinel messages (status + category);
  raw request URLs, response bodies, and transport errors are never included.
- `internal/redact` provides `URL`, `Text`, `Error` helpers that redact sensitive
  query parameters (`devpassword`, `sspassword`, `password`, `token`, `secret`,
  `key`, …) and userinfo. Tests assert credentials never appear in URL/error
  output.
- Provider status shown in the UI contains only ID, name, configured boolean,
  and a non-secret hint message.

## Local data

- ROMs and media are never uploaded anywhere. Network requests go only to the
  configured metadata provider and its media URLs.
- Media downloads reject loopback, private-network, link-local and multicast
  destinations by default and re-check at dial time to resist DNS rebinding.
  Loopback is allowed only via an explicit test-only `AllowLoopback` option.
- The application does not intentionally log database paths, local ROM paths,
  or environment contents. Log statements use ROM/system IDs and sanitized
  provider errors.
- Database and cache live under the per-user config directory
  (`LIGHTSCRAPER_DATA_DIR` can override). Cache files are created owner-only
  (`0600`).

## Repository hygiene

- No real API keys, accounts, ROMs, or personal absolute paths are committed.
- Test fixtures are synthetic or clearly attributed minimal samples from
  Batocera's public repository; provider HTTP tests run against localhost
  `httptest` servers with fake credentials.
- Release/CI logs avoid printing environment variables; no secrets are written
  to artifact files.
