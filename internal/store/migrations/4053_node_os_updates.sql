-- A row means a root user allowed the control plane to install OS updates on that node.
CREATE TABLE node_os_updates (
    node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    enabled_by TEXT NOT NULL DEFAULT '',
    enabled_at TEXT NOT NULL
);
