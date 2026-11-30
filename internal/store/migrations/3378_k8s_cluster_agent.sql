-- A cluster reached through an outbound agent: the node that serves it, a node role marker so
-- such nodes never take app placement, and the cluster a join token is minted for.
ALTER TABLE k8s_clusters ADD COLUMN agent_node_id TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN role TEXT NOT NULL DEFAULT '';
ALTER TABLE node_join_tokens ADD COLUMN k8s_cluster TEXT NOT NULL DEFAULT '';
