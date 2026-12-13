-- The structured fix request assembled for a failed pipeline run, as JSON; one per run, replaced when proposed again.
CREATE TABLE pipeline_fix_requests (
    run_id     TEXT NOT NULL PRIMARY KEY REFERENCES pipeline_runs(id) ON DELETE CASCADE,
    body       TEXT NOT NULL,
    created_at TEXT NOT NULL
);
