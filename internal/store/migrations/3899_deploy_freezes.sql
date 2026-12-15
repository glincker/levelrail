-- Named deploy freezes: a one-off range or a weekly recurring window, scoped to everything,
-- one environment or a list of apps. Evaluated beside the older cron windows.
CREATE TABLE deploy_freezes (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('once', 'weekly')),
    starts_at TEXT NOT NULL DEFAULT '',
    ends_at TEXT NOT NULL DEFAULT '',
    weekdays TEXT NOT NULL DEFAULT '[]',
    start_time TEXT NOT NULL DEFAULT '',
    duration_minutes INTEGER NOT NULL DEFAULT 0,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    scope TEXT NOT NULL CHECK (scope IN ('all', 'environment', 'apps')),
    environment TEXT NOT NULL DEFAULT '',
    apps TEXT NOT NULL DEFAULT '[]',
    reason TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
