-- Opt in dependency aware push filtering, and the recorded reason of each filtered push.
ALTER TABLE service_git_sources ADD COLUMN dependency_filter INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS git_push_decisions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    service_name TEXT NOT NULL,
    commit_sha   TEXT NOT NULL DEFAULT '',
    ref          TEXT NOT NULL DEFAULT '',
    rebuild      INTEGER NOT NULL,
    code         TEXT NOT NULL,
    reason       TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_git_push_decisions_service ON git_push_decisions (service_name, id);
