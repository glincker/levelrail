-- Replica nodes of a spread app that must be cleaned up, written before the deploy so a control plane restart cannot lose them.
CREATE TABLE spread_cleanup_nodes (
    service_name TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    node_id      TEXT NOT NULL,
    added_at     TEXT NOT NULL,
    PRIMARY KEY (service_name, node_id)
);
CREATE INDEX spread_cleanup_nodes_node ON spread_cleanup_nodes (node_id);
