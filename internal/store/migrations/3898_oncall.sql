-- On-call rotations with overrides, and the escalation steps already sent for a firing alert.
CREATE TABLE oncall_schedules (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    handoff TEXT NOT NULL DEFAULT 'weekly' CHECK (handoff IN ('daily', 'weekly')),
    handoff_weekday INTEGER NOT NULL DEFAULT 1 CHECK (handoff_weekday BETWEEN 0 AND 6),
    handoff_time TEXT NOT NULL DEFAULT '09:00',
    start_date TEXT NOT NULL,
    app TEXT NOT NULL DEFAULT '',
    default_channel_id TEXT NOT NULL DEFAULT '',
    steps TEXT NOT NULL DEFAULT '[]',
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE oncall_members (
    schedule_id TEXT NOT NULL REFERENCES oncall_schedules(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    user_id TEXT NOT NULL,
    channel_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (schedule_id, position)
);
CREATE TABLE oncall_overrides (
    id TEXT PRIMARY KEY,
    schedule_id TEXT NOT NULL REFERENCES oncall_schedules(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    channel_id TEXT NOT NULL DEFAULT '',
    starts_at TEXT NOT NULL,
    ends_at TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_oncall_overrides_schedule ON oncall_overrides (schedule_id, starts_at);
CREATE TABLE oncall_escalations (
    schedule_id TEXT NOT NULL REFERENCES oncall_schedules(id) ON DELETE CASCADE,
    rule_id TEXT NOT NULL,
    since TEXT NOT NULL,
    step INTEGER NOT NULL,
    sent_at TEXT NOT NULL,
    PRIMARY KEY (schedule_id, rule_id, since, step)
);
