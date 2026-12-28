-- Adds storage for deploy gates.
CREATE TABLE deploy_gates (
    app_name        TEXT PRIMARY KEY,
    url             TEXT NOT NULL,
    timeout_seconds INTEGER NOT NULL,
    on_timeout      TEXT NOT NULL
);

CREATE TABLE deploy_gate_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    app_name   TEXT NOT NULL,
    deploy_id  TEXT NOT NULL,
    status     TEXT NOT NULL,
    allowed    INTEGER NOT NULL,
    reason     TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_deploy_gate_runs_app ON deploy_gate_runs (app_name, id);
