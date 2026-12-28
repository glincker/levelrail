-- Adds storage for disk health history and self test times.
CREATE TABLE disk_health_readings (
    node_id      TEXT NOT NULL,
    disk         TEXT NOT NULL,
    at           TEXT NOT NULL,
    passed       INTEGER,
    reallocated  INTEGER,
    pending      INTEGER,
    media_errors INTEGER,
    percent_used INTEGER,
    celsius      INTEGER,
    PRIMARY KEY (node_id, disk, at)
);

CREATE TABLE disk_selftests (
    node_id    TEXT NOT NULL,
    disk       TEXT NOT NULL,
    kind       TEXT NOT NULL,
    started_at TEXT NOT NULL,
    PRIMARY KEY (node_id, disk, kind)
);
