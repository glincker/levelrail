-- Branch deploys can own a database. The strategy is none, fresh or seed, and
-- none (no change for existing apps) is the default.
ALTER TABLE branch_deploy_settings ADD COLUMN database_strategy TEXT NOT NULL DEFAULT 'none';

-- One row per database a branch deploy created. instance_id pins the exact
-- desired_databases incarnation, so cleanup never removes a later database
-- that reuses the name.
CREATE TABLE branch_deploy_databases (
    id               TEXT PRIMARY KEY,
    branch_deploy_id TEXT NOT NULL REFERENCES branch_deploys (id),
    database_name    TEXT NOT NULL UNIQUE,
    source_key       TEXT NOT NULL,
    engine           TEXT NOT NULL,
    version          TEXT NOT NULL,
    status           TEXT NOT NULL,
    status_reason    TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    instance_id      TEXT NOT NULL,
    strategy         TEXT NOT NULL,
    UNIQUE (branch_deploy_id, source_key)
);
