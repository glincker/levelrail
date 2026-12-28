-- What each SQL engine backup holds, one row per logical database. A backup
-- with no rows predates this and holds only the main database.
CREATE TABLE backup_contents (
    backup_history_id TEXT NOT NULL REFERENCES backup_history(id) ON DELETE CASCADE,
    database_name     TEXT NOT NULL,
    is_main           INTEGER NOT NULL DEFAULT 0,
    bytes             INTEGER NOT NULL DEFAULT 0,
    logins            INTEGER NOT NULL DEFAULT 0,
    checksum_sha256   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (backup_history_id, database_name)
);
