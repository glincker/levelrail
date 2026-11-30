-- One row: the instance-wide emergency lock. Persisted so a restart cannot lift it.
CREATE TABLE IF NOT EXISTS emergency_lock (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    locked      INTEGER NOT NULL DEFAULT 0,
    reason      TEXT NOT NULL DEFAULT '',
    locked_by   TEXT NOT NULL DEFAULT '',
    locked_at   TEXT NOT NULL DEFAULT '',
    unlock_by   TEXT NOT NULL DEFAULT '',
    unlock_at   TEXT NOT NULL DEFAULT ''
);
