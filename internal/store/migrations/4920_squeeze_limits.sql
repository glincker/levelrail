-- The limit an app had before a reclaim limit was applied, so one call restores it.
CREATE TABLE squeeze_limits (
    app_name        TEXT PRIMARY KEY,
    previous_memory INTEGER NOT NULL,
    applied_memory  INTEGER NOT NULL,
    applied_at      TEXT NOT NULL
);
