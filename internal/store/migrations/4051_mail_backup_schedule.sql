-- One backup schedule per mail app. anchor_at is the point the next cron time is
-- counted from: saving sets it, and every claimed run moves it, so a run missed
-- while the control plane was down happens once. No row means no schedule.
CREATE TABLE mail_backup_schedules (
    app         TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL DEFAULT 0,
    cron        TEXT NOT NULL,
    keep        INTEGER NOT NULL,
    anchor_at   TEXT NOT NULL,
    last_run_at TEXT NOT NULL DEFAULT '',
    last_status TEXT NOT NULL DEFAULT '',
    last_error  TEXT NOT NULL DEFAULT ''
);
