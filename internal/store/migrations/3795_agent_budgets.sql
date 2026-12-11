-- Per agent daily caps on deploys and deletes; 0 means no cap.
ALTER TABLE agents ADD COLUMN max_deploys_per_day INTEGER NOT NULL DEFAULT 0;
ALTER TABLE agents ADD COLUMN max_deletes_per_day INTEGER NOT NULL DEFAULT 0;

CREATE TABLE agent_action_counts (
    agent_id TEXT NOT NULL,
    day TEXT NOT NULL,
    kind TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (agent_id, day, kind)
);
