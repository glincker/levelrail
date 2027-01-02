-- Early wakes made ahead of a predicted visit, and whether each was used.
CREATE TABLE wake_ahead_wakes (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    service_name   TEXT NOT NULL,
    window_start   TEXT NOT NULL,
    window_end     TEXT NOT NULL,
    woke_at        TEXT NOT NULL,
    sleep_event_id INTEGER NOT NULL DEFAULT 0,
    result         TEXT NOT NULL,
    used_at        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_wake_ahead_wakes_service ON wake_ahead_wakes (service_name, woke_at);
CREATE INDEX idx_wake_ahead_wakes_result ON wake_ahead_wakes (result);
