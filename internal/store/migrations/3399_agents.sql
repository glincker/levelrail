-- AI agents as principals owned by one user; tokens link to them through agent_tokens.
CREATE TABLE agents (
    id TEXT PRIMARY KEY,
    owner_user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    client_kind TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    suspended_by TEXT NOT NULL DEFAULT '',
    abilities TEXT NOT NULL,
    production_requested INTEGER NOT NULL DEFAULT 0,
    production_approved_by TEXT NOT NULL DEFAULT '',
    production_approved_at TEXT,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    last_active_at TEXT,
    revoked_at TEXT,
    revoked_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_agents_owner ON agents (owner_user_id);

-- Rows are never deleted: they attribute past audit entries to an agent.
CREATE TABLE agent_tokens (
    token_id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL
);
CREATE INDEX idx_agent_tokens_agent ON agent_tokens (agent_id);
