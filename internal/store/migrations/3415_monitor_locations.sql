-- Per location outcomes of monitors that run from more than the control plane.
CREATE TABLE monitor_location_results (
    monitor_id  TEXT    NOT NULL,
    at          INTEGER NOT NULL,
    location    TEXT    NOT NULL,
    status      TEXT    NOT NULL,
    latency_ms  INTEGER NOT NULL DEFAULT 0,
    code        INTEGER NOT NULL DEFAULT 0,
    reason      TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (monitor_id, at, location)
) WITHOUT ROWID;
