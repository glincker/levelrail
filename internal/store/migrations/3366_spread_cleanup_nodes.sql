-- Replica nodes of a spread app that must be cleaned up, written before the deploy so a control plane restart cannot lose them.
-- added_at is when the node first may have held a replica (max age), attempted_at the last cleanup try (retry wait).
CREATE TABLE spread_cleanup_nodes (
    service_name TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    node_id      TEXT NOT NULL,
    added_at     TEXT NOT NULL,
    attempted_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (service_name, node_id)
);
CREATE INDEX spread_cleanup_nodes_node ON spread_cleanup_nodes (node_id);
