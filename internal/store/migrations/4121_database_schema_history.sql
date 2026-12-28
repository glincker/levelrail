-- The last schema seen per database, and one row for each observed change.
CREATE TABLE IF NOT EXISTS database_schema_state (
    database_name TEXT PRIMARY KEY,
    snapshot      TEXT NOT NULL,
    checked_at    TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS database_schema_changes (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    database_name TEXT NOT NULL,
    at            TEXT NOT NULL,
    changes       TEXT NOT NULL,
    deploys       TEXT NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS idx_database_schema_changes_db ON database_schema_changes (database_name, id);
