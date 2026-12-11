-- Per agent daily caps on deploys and deletes; 0 means no cap. The agents
-- columns are added by guardedColumns in migrate_guarded.go, idempotently.

CREATE TABLE IF NOT EXISTS agent_action_counts (
    agent_id TEXT NOT NULL,
    day TEXT NOT NULL,
    kind TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, day, kind)
);
