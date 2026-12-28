-- Backup schedule and run history for databases this platform connects to but does not run.
CREATE TABLE IF NOT EXISTS external_database_backups (
    name        TEXT PRIMARY KEY,
    target_id   TEXT NOT NULL,
    schedule    TEXT NOT NULL,
    timezone    TEXT NOT NULL DEFAULT '',
    retain      INTEGER NOT NULL DEFAULT 0,
    retain_days INTEGER NOT NULL DEFAULT 0,
    paused      INTEGER NOT NULL DEFAULT 0,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS external_database_backup_runs (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    target_id      TEXT NOT NULL,
    object_key     TEXT NOT NULL DEFAULT '',
    codec          TEXT NOT NULL DEFAULT '',
    engine_version TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL,
    size_bytes     INTEGER NOT NULL DEFAULT 0,
    checksum       TEXT NOT NULL DEFAULT '',
    error          TEXT NOT NULL DEFAULT '',
    started_at     TEXT NOT NULL,
    finished_at    TEXT NOT NULL DEFAULT '',
    test_status    TEXT NOT NULL DEFAULT '',
    test_detail    TEXT NOT NULL DEFAULT '',
    tested_at      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_external_database_backup_runs_name
    ON external_database_backup_runs (name, started_at);
