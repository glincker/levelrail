-- One AI written summary per failed deploy: a short cause and next step.
CREATE TABLE IF NOT EXISTS deploy_ai_summaries (
    deploy_id  TEXT PRIMARY KEY,
    app_name   TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL,
    cause      TEXT NOT NULL DEFAULT '',
    next_step  TEXT NOT NULL DEFAULT '',
    provider   TEXT NOT NULL DEFAULT '',
    model      TEXT NOT NULL DEFAULT '',
    error      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
