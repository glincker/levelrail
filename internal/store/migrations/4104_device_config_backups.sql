-- Scheduled configuration exports of routers and switches. Exported content is stored encrypted as secrets, never here.
CREATE TABLE IF NOT EXISTS device_config_sources (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL UNIQUE,
    kind           TEXT NOT NULL,
    address        TEXT NOT NULL,
    username       TEXT NOT NULL,
    fingerprint    TEXT NOT NULL DEFAULT '',
    interval_hours INTEGER NOT NULL DEFAULT 24,
    retain         INTEGER NOT NULL DEFAULT 30,
    last_run_at    TEXT NOT NULL DEFAULT '',
    last_error     TEXT NOT NULL DEFAULT '',
    last_change_at TEXT NOT NULL DEFAULT '',
    change_unread  INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS device_config_versions (
    id         TEXT PRIMARY KEY,
    source_id  TEXT NOT NULL REFERENCES device_config_sources(id) ON DELETE CASCADE,
    sha256     TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_device_config_versions_source
    ON device_config_versions (source_id, created_at);
