-- One row per observed container restart. Trimmed per app on insert, so a
-- crash loop cannot grow the table past the runtime retention setting.
CREATE TABLE restart_events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    service_name TEXT NOT NULL,
    container    TEXT NOT NULL,
    at           TEXT NOT NULL,
    exit_code    INTEGER,
    oom_killed   INTEGER NOT NULL DEFAULT 0,
    UNIQUE (service_name, container, at)
);

CREATE INDEX idx_restart_events_service_at ON restart_events (service_name, at);
