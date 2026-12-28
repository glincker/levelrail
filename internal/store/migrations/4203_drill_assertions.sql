-- One read-only check a restore drill runs against the restored copy.
CREATE TABLE drill_assertions (
    database_name TEXT PRIMARY KEY,
    query         TEXT NOT NULL,
    op            TEXT NOT NULL,
    expected      TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL
);
