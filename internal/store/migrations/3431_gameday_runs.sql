-- Game day reports: the latest timed recovery run must outlive a restart and feed the DR settings view.
CREATE TABLE gameday_runs (
    id          TEXT PRIMARY KEY,
    state       TEXT NOT NULL,
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT '',
    report      TEXT NOT NULL
);
CREATE INDEX idx_gameday_runs_started ON gameday_runs (started_at);
