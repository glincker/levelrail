-- Template upgrade runs, kept so progress and outcomes survive a control plane restart.
-- Bounded per app by the templates.upgrade_run_history runtime setting.
CREATE TABLE template_upgrade_runs (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    app_id            TEXT NOT NULL,
    state             TEXT NOT NULL,
    message           TEXT NOT NULL DEFAULT '',
    from_revision     INTEGER NOT NULL DEFAULT 0,
    to_revision       INTEGER NOT NULL DEFAULT 0,
    rollback_revision INTEGER NOT NULL DEFAULT 0,
    started_at        TEXT NOT NULL,
    finished_at       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX template_upgrade_runs_app ON template_upgrade_runs(app_id, id);
CREATE INDEX template_upgrade_runs_state ON template_upgrade_runs(state);
