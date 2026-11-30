-- How a cluster is reached: remote (default), local (loopback or private API server) or agent (reserved).
ALTER TABLE k8s_clusters ADD COLUMN kind TEXT NOT NULL DEFAULT 'remote';
