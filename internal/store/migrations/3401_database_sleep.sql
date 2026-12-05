-- Manual database sleep: its own state, and sleep history shared with apps by resource kind.
CREATE TABLE IF NOT EXISTS database_sleep (
    name             TEXT PRIMARY KEY REFERENCES desired_databases(name) ON DELETE CASCADE,
    enabled          INTEGER NOT NULL DEFAULT 0,
    idle_minutes     INTEGER NOT NULL DEFAULT 0,
    sleeping         INTEGER NOT NULL DEFAULT 0,
    since            TEXT NOT NULL DEFAULT '',
    auto             INTEGER NOT NULL DEFAULT 0,
    last_wake_reason TEXT NOT NULL DEFAULT ''
);

-- Anything that starts a database (start, restore, upgrade) ends its sleep, so no stale mark survives.
CREATE TRIGGER IF NOT EXISTS database_sleep_clear_on_start
AFTER UPDATE OF suspended ON desired_databases
WHEN NEW.suspended = 0
BEGIN
    UPDATE database_sleep SET sleeping = 0, since = '' WHERE name = NEW.name AND sleeping = 1;
END;

ALTER TABLE sleep_events ADD COLUMN resource_kind TEXT NOT NULL DEFAULT 'app';
