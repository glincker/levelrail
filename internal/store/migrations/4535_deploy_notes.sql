-- A short operator note on one deploy attempt, e.g. why not to roll back to it.
CREATE TABLE deploy_notes (
    deploy_attempt_id TEXT PRIMARY KEY,
    service_name      TEXT NOT NULL,
    note              TEXT NOT NULL,
    updated_by        TEXT NOT NULL DEFAULT '',
    updated_at        TEXT NOT NULL
);
