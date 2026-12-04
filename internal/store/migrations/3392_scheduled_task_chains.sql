-- after_task_id has no foreign key: a chained job whose upstream vanishes stays dormant instead of reverting to cron.
CREATE TABLE scheduled_task_chains (
    task_id       TEXT PRIMARY KEY REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
    after_task_id TEXT NOT NULL
);
CREATE INDEX idx_scheduled_task_chains_after ON scheduled_task_chains(after_task_id);

-- One row per (follower, upstream run) so a success starts a follower at most once, across restarts.
CREATE TABLE scheduled_task_chain_fires (
    task_id         TEXT NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
    upstream_run_id TEXT NOT NULL,
    fired_at        TEXT NOT NULL,
    PRIMARY KEY (task_id, upstream_run_id)
);
