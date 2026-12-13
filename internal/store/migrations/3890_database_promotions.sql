-- A requested promotion of a read replica to primary. One open request per database.
CREATE TABLE database_promotions (
    id TEXT PRIMARY KEY,
    database_name TEXT NOT NULL,
    node_id TEXT NOT NULL,
    zone TEXT NOT NULL,
    fence_proof TEXT NOT NULL,
    fence_epoch INTEGER NOT NULL,
    lag_seconds INTEGER,
    state TEXT NOT NULL DEFAULT 'requested',
    requested_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE UNIQUE INDEX database_promotions_open ON database_promotions (database_name) WHERE state = 'requested';
