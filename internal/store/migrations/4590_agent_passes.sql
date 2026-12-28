-- A task pass limits one agent's changes to the listed apps.
CREATE TABLE agent_passes (
	agent_id TEXT PRIMARY KEY,
	apps TEXT NOT NULL
);
