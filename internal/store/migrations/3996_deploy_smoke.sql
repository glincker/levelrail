-- Paths an app must answer after each cutover, and what to do when one does
-- not. No row, or enabled = 0, means nothing is checked.
CREATE TABLE deploy_smoke_settings (
    service_name TEXT PRIMARY KEY,
    enabled      INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    checks       TEXT NOT NULL DEFAULT '[]',
    on_failure   TEXT NOT NULL DEFAULT 'notify' CHECK (on_failure IN ('notify', 'rollback')),
    attempts     INTEGER CHECK (attempts IS NULL OR attempts >= 1),
    timeout_ms   INTEGER CHECK (timeout_ms IS NULL OR timeout_ms >= 1),
    updated_at   TEXT NOT NULL
);

-- At most one automatic and one manual result per deploy, so the table never
-- outgrows the deploy history and a release is judged once.
CREATE TABLE deploy_smoke_runs (
    deploy_attempt_id TEXT NOT NULL,
    trigger_kind      TEXT NOT NULL CHECK (trigger_kind IN ('auto', 'manual')),
    service_name      TEXT NOT NULL,
    status            TEXT NOT NULL CHECK (status IN ('passed', 'failed', 'skipped')),
    attempts          INTEGER NOT NULL DEFAULT 1,
    message           TEXT NOT NULL DEFAULT '',
    results           TEXT NOT NULL DEFAULT '[]',
    finished_at       TEXT NOT NULL,
    PRIMARY KEY (deploy_attempt_id, trigger_kind)
);
