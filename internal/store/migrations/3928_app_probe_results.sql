-- Recent liveness and startup probe results per app, trimmed on insert.
CREATE TABLE app_probe_results (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    app_name        TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    at              INTEGER NOT NULL,
    kind            TEXT NOT NULL,
    target          TEXT NOT NULL,
    outcome         TEXT NOT NULL,
    reason          TEXT NOT NULL DEFAULT '',
    latency_ms      INTEGER NOT NULL DEFAULT 0,
    restart_skipped INTEGER NOT NULL DEFAULT 0,
    UNIQUE (app_name, target, kind, at)
);
CREATE INDEX idx_app_probe_results_app ON app_probe_results (app_name, at);
