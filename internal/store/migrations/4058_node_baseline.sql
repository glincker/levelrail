-- The latest security relevant snapshot of each server and the one an operator accepted.
CREATE TABLE node_baselines (
    node_id     TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    snapshot    TEXT NOT NULL,
    snapshot_at TEXT NOT NULL,
    accepted    TEXT NOT NULL DEFAULT '',
    accepted_at TEXT NOT NULL DEFAULT '',
    accepted_by TEXT NOT NULL DEFAULT ''
);
