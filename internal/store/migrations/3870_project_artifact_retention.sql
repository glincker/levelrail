-- Per-project retention for pipeline artifacts. A row overrides the global defaults; 0 means no limit on that axis.
CREATE TABLE project_artifact_retention (
    project_id TEXT NOT NULL PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    keep_runs  INTEGER NOT NULL DEFAULT 0,
    keep_days  INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);
