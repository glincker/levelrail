-- Index changes applied from the advisor; a dropped index keeps its definition for undo.
CREATE TABLE IF NOT EXISTS database_index_fixes (
    id            TEXT PRIMARY KEY,
    database_name TEXT NOT NULL,
    schema_name   TEXT NOT NULL,
    table_name    TEXT NOT NULL DEFAULT '',
    index_name    TEXT NOT NULL,
    action        TEXT NOT NULL,
    definition    TEXT NOT NULL DEFAULT '',
    state         TEXT NOT NULL,
    error         TEXT NOT NULL DEFAULT '',
    requested_by  TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS database_index_fixes_by_db ON database_index_fixes (database_name, created_at);
