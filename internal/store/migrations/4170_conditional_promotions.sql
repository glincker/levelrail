-- Adds storage for conditional promotions.
CREATE TABLE conditional_promotions (
    scheduled_deploy_id TEXT PRIMARY KEY,
    healthy_seconds     INTEGER NOT NULL,
    created_at          TEXT NOT NULL
);
