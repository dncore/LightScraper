-- LS-T004/T007 library, metadata, media and task persistence.
-- No credentials are stored in any table: provider secrets come from the
-- environment at runtime and are never persisted.

CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE systems (
    id         TEXT PRIMARY KEY,
    path       TEXT NOT NULL,
    extensions TEXT NOT NULL DEFAULT '[]',
    rom_count  INTEGER NOT NULL DEFAULT 0,
    present    INTEGER NOT NULL DEFAULT 1,
    scanned_at TEXT NOT NULL
);

CREATE TABLE roms (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    system_id       TEXT NOT NULL REFERENCES systems(id) ON DELETE CASCADE,
    relative_path   TEXT NOT NULL,
    name            TEXT NOT NULL,
    extension       TEXT NOT NULL,
    size_bytes      INTEGER NOT NULL,
    mod_time        TEXT NOT NULL,
    display_name    TEXT NOT NULL,
    present         INTEGER NOT NULL DEFAULT 1,
    crc32           TEXT NOT NULL DEFAULT '',
    md5             TEXT NOT NULL DEFAULT '',
    metadata_json   TEXT NOT NULL DEFAULT '',
    match_status    TEXT NOT NULL DEFAULT '',
    match_score     REAL NOT NULL DEFAULT 0,
    match_reason    TEXT NOT NULL DEFAULT '',
    provider_id     TEXT NOT NULL DEFAULT '',
    provider_game_id TEXT NOT NULL DEFAULT '',
    candidates_json TEXT NOT NULL DEFAULT '',
    scraped_at      TEXT NOT NULL DEFAULT '',
    last_error      TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL,
    UNIQUE (system_id, relative_path)
);

CREATE INDEX idx_roms_system ON roms(system_id);
CREATE INDEX idx_roms_present ON roms(present);
CREATE INDEX idx_roms_match_status ON roms(match_status);

CREATE TABLE media_assets (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    rom_id       INTEGER NOT NULL REFERENCES roms(id) ON DELETE CASCADE,
    media_type   TEXT NOT NULL,
    source_url   TEXT NOT NULL DEFAULT '',
    cache_path   TEXT NOT NULL DEFAULT '',
    sha256       TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL DEFAULT '',
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    width        INTEGER NOT NULL DEFAULT 0,
    height       INTEGER NOT NULL DEFAULT 0,
    state        TEXT NOT NULL DEFAULT 'pending',
    error        TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL,
    UNIQUE (rom_id, media_type)
);

CREATE INDEX idx_media_assets_rom ON media_assets(rom_id);

CREATE TABLE apply_log (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    system_id     TEXT NOT NULL,
    rom_id        INTEGER NOT NULL DEFAULT 0,
    relative_path TEXT NOT NULL DEFAULT '',
    field         TEXT NOT NULL,
    action        TEXT NOT NULL,
    old_value     TEXT NOT NULL DEFAULT '',
    new_value     TEXT NOT NULL DEFAULT '',
    backup_path   TEXT NOT NULL DEFAULT '',
    applied_at    TEXT NOT NULL
);

CREATE INDEX idx_apply_log_system ON apply_log(system_id, applied_at);

CREATE TABLE tasks (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    type          TEXT NOT NULL,
    state         TEXT NOT NULL,
    progress_done INTEGER NOT NULL DEFAULT 0,
    progress_total INTEGER NOT NULL DEFAULT 0,
    message       TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT '',
    payload_json  TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL,
    started_at    TEXT NOT NULL DEFAULT '',
    finished_at   TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL
);

CREATE INDEX idx_tasks_state ON tasks(state);

CREATE TABLE task_items (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id       INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    rom_id        INTEGER NOT NULL DEFAULT 0,
    system_id     TEXT NOT NULL DEFAULT '',
    relative_path TEXT NOT NULL DEFAULT '',
    state         TEXT NOT NULL DEFAULT 'queued',
    attempts      INTEGER NOT NULL DEFAULT 0,
    error         TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL,
    UNIQUE (task_id, rom_id)
);

CREATE INDEX idx_task_items_task_state ON task_items(task_id, state);
