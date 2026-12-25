-- Refreshing a branch from its parent on a cron schedule. A row goes with its branch.
-- known_columns is a JSON list of the parent's columns when the schedule was saved. new_columns are those that paused it.
-- last_due is the unix second of the newest occurrence already claimed, so no occurrence runs twice.
CREATE TABLE database_branch_refreshes (
    branch_id      TEXT PRIMARY KEY REFERENCES database_branches(id) ON DELETE CASCADE,
    principal_type TEXT NOT NULL,
    principal_id   TEXT NOT NULL,
    cron           TEXT NOT NULL,
    timezone       TEXT NOT NULL DEFAULT 'UTC',
    enabled        INTEGER NOT NULL DEFAULT 1,
    paused_reason  TEXT NOT NULL DEFAULT '',
    known_columns  TEXT NOT NULL DEFAULT '[]',
    new_columns    TEXT NOT NULL DEFAULT '[]',
    last_due       INTEGER NOT NULL,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

-- started_by is schedule or manual. reason is always one of our own sentences, never database text.
CREATE TABLE database_branch_refresh_runs (
    id              TEXT PRIMARY KEY,
    branch_id       TEXT NOT NULL REFERENCES database_branches(id) ON DELETE CASCADE,
    started_by      TEXT NOT NULL,
    principal_type  TEXT NOT NULL,
    principal_id    TEXT NOT NULL,
    due_at          INTEGER NOT NULL,
    status          TEXT NOT NULL,
    reason          TEXT NOT NULL DEFAULT '',
    ruleset_version INTEGER NOT NULL DEFAULT 0,
    duration_ms     INTEGER NOT NULL DEFAULT 0,
    started_at      TEXT NOT NULL,
    finished_at     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_database_branch_refresh_runs_branch ON database_branch_refresh_runs (branch_id, due_at);
-- Two refreshes of one branch can never run at once, whoever starts them.
CREATE UNIQUE INDEX idx_database_branch_refresh_runs_running ON database_branch_refresh_runs (branch_id) WHERE status = 'running';
