-- Scheduled NAS health polls and what was last alerted per host.
CREATE TABLE nas_health_history (
    host TEXT NOT NULL,
    checked_at TEXT NOT NULL,
    reachable INTEGER NOT NULL,
    status TEXT NOT NULL,
    problems TEXT NOT NULL DEFAULT '[]',
    max_disk_temp_c INTEGER NOT NULL DEFAULT 0,
    max_volume_used_percent INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_nas_health_history_host ON nas_health_history (host, checked_at);

CREATE TABLE nas_health_state (
    host TEXT PRIMARY KEY,
    alerted TEXT NOT NULL DEFAULT '',
    pending TEXT NOT NULL DEFAULT '',
    pending_count INTEGER NOT NULL DEFAULT 0
);
