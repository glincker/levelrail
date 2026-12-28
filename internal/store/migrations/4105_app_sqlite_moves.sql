-- One row per app: the state of its move from a SQLite file to a managed Postgres.
CREATE TABLE IF NOT EXISTS app_sqlite_moves (
    app           TEXT PRIMARY KEY,
    volume        TEXT NOT NULL,
    path          TEXT NOT NULL,
    database_name TEXT NOT NULL,
    env_var       TEXT NOT NULL DEFAULT '',
    phase         TEXT NOT NULL,
    detail        TEXT NOT NULL DEFAULT '',
    tables        TEXT NOT NULL DEFAULT '[]',
    prev_database TEXT NOT NULL DEFAULT '',
    prev_field    TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL
);
