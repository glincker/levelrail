-- Scheduled maintenance of one node: cordon, optional drain and alert muting for a time range.
CREATE TABLE node_maintenance_windows (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    starts_at TEXT NOT NULL,
    ends_at TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    weekly INTEGER NOT NULL DEFAULT 0 CHECK (weekly IN (0, 1)),
    drain INTEGER NOT NULL DEFAULT 0 CHECK (drain IN (0, 1)),
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active')),
    cordoned INTEGER NOT NULL DEFAULT 0 CHECK (cordoned IN (0, 1)),
    drain_started INTEGER NOT NULL DEFAULT 0 CHECK (drain_started IN (0, 1)),
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_node_maintenance_windows_node ON node_maintenance_windows (node_id, starts_at);
