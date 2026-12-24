-- SQL statements a person asked to run on a cron schedule against a managed database, and their runs.
-- last_due is the unix second of the newest occurrence already claimed, so no occurrence runs twice.
CREATE TABLE database_sql_schedules (
    id             TEXT PRIMARY KEY,
    database_name  TEXT NOT NULL,
    name           TEXT NOT NULL,
    principal_type TEXT NOT NULL,
    principal_id   TEXT NOT NULL,
    sql_text       TEXT NOT NULL,
    fingerprint    TEXT NOT NULL,
    writes         INTEGER NOT NULL DEFAULT 0,
    cron           TEXT NOT NULL,
    timezone       TEXT NOT NULL DEFAULT 'UTC',
    enabled        INTEGER NOT NULL DEFAULT 1,
    paused_reason  TEXT NOT NULL DEFAULT '',
    last_due       INTEGER NOT NULL,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    UNIQUE (database_name, principal_type, principal_id, name)
);

-- reason is always one of our own sentences, never database text. sample is masked JSON of the first rows.
CREATE TABLE database_sql_runs (
    id          TEXT PRIMARY KEY,
    schedule_id TEXT NOT NULL REFERENCES database_sql_schedules(id) ON DELETE CASCADE,
    due_at      INTEGER NOT NULL,
    status      TEXT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    row_count   INTEGER,
    truncated   INTEGER NOT NULL DEFAULT 0,
    sample      TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_database_sql_runs_schedule ON database_sql_runs (schedule_id, due_at);
