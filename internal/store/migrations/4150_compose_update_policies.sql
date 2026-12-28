-- Adds storage for compose image update policy per stack.
CREATE TABLE compose_update_policies (
    app_id         TEXT PRIMARY KEY,
    auto_apply     INTEGER NOT NULL DEFAULT 0,
    window_cron    TEXT NOT NULL DEFAULT '',
    window_minutes INTEGER NOT NULL DEFAULT 0,
    last_result    TEXT NOT NULL DEFAULT '',
    last_run_at    TEXT NOT NULL DEFAULT ''
);
