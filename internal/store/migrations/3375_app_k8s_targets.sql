-- Marks an app as deployed to a connected Kubernetes cluster instead of a local container.
CREATE TABLE IF NOT EXISTS app_k8s_targets (
    app          TEXT PRIMARY KEY,
    cluster_name TEXT NOT NULL,
    namespace    TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_app_k8s_targets_cluster ON app_k8s_targets (cluster_name);
