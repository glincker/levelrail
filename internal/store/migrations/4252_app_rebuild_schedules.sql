-- Weekly rebuild schedule per app, so base image fixes reach running apps.
CREATE TABLE app_rebuild_schedules (
    app_name      TEXT PRIMARY KEY,
    cron          TEXT NOT NULL,
    timezone      TEXT NOT NULL DEFAULT 'UTC',
    next_fire_at  TEXT NOT NULL DEFAULT '',
    last_fired_at TEXT NOT NULL DEFAULT '',
    last_result   TEXT NOT NULL DEFAULT ''
);
