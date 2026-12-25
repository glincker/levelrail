-- One run of an image in a project, without an app. env_names holds names only, never values;
-- command, reason and output are masked before they are stored.
CREATE TABLE image_jobs (
    id               TEXT PRIMARY KEY,
    project_id       TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment_id   TEXT NOT NULL DEFAULT '',
    image            TEXT NOT NULL,
    image_ref        TEXT NOT NULL,
    command          TEXT NOT NULL DEFAULT '',
    env_names        TEXT NOT NULL DEFAULT '[]',
    memory_limit_mb  INTEGER NOT NULL DEFAULT 0,
    cpu_limit_millis INTEGER NOT NULL DEFAULT 0,
    timeout_seconds  INTEGER NOT NULL DEFAULT 0,
    status           TEXT NOT NULL,
    reason           TEXT NOT NULL DEFAULT '',
    exit_code        INTEGER,
    output           TEXT NOT NULL DEFAULT '',
    output_start     INTEGER NOT NULL DEFAULT 0,
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    started_at       TEXT NOT NULL DEFAULT '',
    finished_at      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_image_jobs_project ON image_jobs (project_id, created_at);
