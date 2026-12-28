-- Weekly maintenance window in which a server installs updates on its own.
CREATE TABLE patch_windows (
    node_id     TEXT PRIMARY KEY,
    weekdays    TEXT NOT NULL,
    start_hour  INTEGER NOT NULL,
    hours       INTEGER NOT NULL,
    timezone    TEXT NOT NULL DEFAULT 'UTC',
    reboot      INTEGER NOT NULL DEFAULT 0,
    last_window TEXT NOT NULL DEFAULT '',
    last_status TEXT NOT NULL DEFAULT '',
    last_detail TEXT NOT NULL DEFAULT '',
    last_run_at TEXT NOT NULL DEFAULT ''
);
