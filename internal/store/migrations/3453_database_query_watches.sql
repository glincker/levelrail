-- Watches on saved database queries: one row per saved query that is run on a schedule and alerts on its first cell.
CREATE TABLE IF NOT EXISTS database_query_watches (
    id               TEXT PRIMARY KEY,
    database_name    TEXT NOT NULL,
    saved_query_id   TEXT NOT NULL,
    principal_type   TEXT NOT NULL,
    principal_id     TEXT NOT NULL,
    interval_seconds INTEGER NOT NULL,
    comparator       TEXT NOT NULL,
    threshold        REAL NOT NULL DEFAULT 0,
    enabled          INTEGER NOT NULL DEFAULT 1,
    state            TEXT NOT NULL DEFAULT 'pending',
    last_value       REAL,
    prev_value       REAL,
    last_error       TEXT NOT NULL DEFAULT '',
    last_run_at      TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    UNIQUE (saved_query_id)
);
CREATE INDEX IF NOT EXISTS idx_database_query_watches_db ON database_query_watches (database_name);
