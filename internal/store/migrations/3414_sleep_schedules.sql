-- Sleep and wake schedules over a set of apps and databases, run as their creator.
CREATE TABLE IF NOT EXISTS sleep_schedules (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    timezone       TEXT NOT NULL,
    sleep_cron     TEXT NOT NULL DEFAULT '',
    wake_cron      TEXT NOT NULL DEFAULT '',
    apps           TEXT NOT NULL DEFAULT '[]',
    databases      TEXT NOT NULL DEFAULT '[]',
    enabled        INTEGER NOT NULL DEFAULT 1,
    principal_type TEXT NOT NULL,
    principal_id   TEXT NOT NULL,
    checked_at     TEXT NOT NULL,
    last_run_at    TEXT NOT NULL DEFAULT '',
    last_result    TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    -- Per creator, so a conflict never reveals another tenant's schedule.
    UNIQUE (principal_type, principal_id, name)
);
