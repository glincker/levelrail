-- CPU and memory a node keeps back from placement, one row per named purpose.
CREATE TABLE node_reservations (
    node_id TEXT NOT NULL,
    purpose TEXT NOT NULL,
    cpu_milli INTEGER NOT NULL DEFAULT 0 CHECK (cpu_milli >= 0),
    memory_bytes INTEGER NOT NULL DEFAULT 0 CHECK (memory_bytes >= 0),
    updated_by TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (node_id, purpose)
);
