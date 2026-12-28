-- Adds storage for release groups.
CREATE TABLE release_groups (
    name                   TEXT PRIMARY KEY,
    apps                   TEXT NOT NULL,
    health_timeout_seconds INTEGER NOT NULL
);

CREATE TABLE release_group_runs (
    id          TEXT PRIMARY KEY,
    group_name  TEXT NOT NULL,
    status      TEXT NOT NULL,
    steps       TEXT NOT NULL,
    actor       TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL
);

CREATE INDEX idx_release_group_runs_group ON release_group_runs (group_name, created_at);
