-- A server without mesh has no nodes row, so its own snapshot is kept without the reference.
CREATE TABLE node_baseline_local (
    node_id     TEXT PRIMARY KEY CHECK (node_id = 'local'),
    snapshot    TEXT NOT NULL,
    snapshot_at TEXT NOT NULL,
    accepted    TEXT NOT NULL DEFAULT '',
    accepted_at TEXT NOT NULL DEFAULT '',
    accepted_by TEXT NOT NULL DEFAULT ''
);
