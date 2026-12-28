-- Adds storage for offline and reboot reports.
CREATE TABLE outage_state (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    heartbeat_at TEXT NOT NULL,
    boot_time    INTEGER NOT NULL,
    uplink_down  TEXT NOT NULL DEFAULT '',
    running      TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE outages (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL,
    started_at     TEXT NOT NULL,
    ended_at       TEXT NOT NULL,
    running_before TEXT NOT NULL DEFAULT '[]'
);
