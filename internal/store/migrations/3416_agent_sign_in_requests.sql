-- AI agents asking to sign in; codes are stored only as hashes and times are unix milliseconds.
CREATE TABLE agent_sign_in_requests (
    id                  TEXT PRIMARY KEY,
    device_code_hash    TEXT NOT NULL UNIQUE,
    user_code_hash      TEXT NOT NULL UNIQUE,
    binding_hash        TEXT NOT NULL DEFAULT '',
    channel             TEXT NOT NULL,
    name                TEXT NOT NULL,
    client_kind         TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    requested_abilities TEXT NOT NULL DEFAULT '[]',
    ip                  TEXT NOT NULL DEFAULT '',
    ip_key              TEXT NOT NULL DEFAULT '',
    user_agent          TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL,
    failed_lookups      INTEGER NOT NULL DEFAULT 0,
    last_poll_at        INTEGER NOT NULL DEFAULT 0,
    poll_interval       INTEGER NOT NULL,
    decided_by          TEXT NOT NULL DEFAULT '',
    decided_at          INTEGER NOT NULL DEFAULT 0,
    granted_abilities   TEXT NOT NULL DEFAULT '[]',
    lifetime_days       INTEGER NOT NULL DEFAULT 0,
    agent_id            TEXT NOT NULL DEFAULT '',
    created_at          INTEGER NOT NULL,
    expires_at          INTEGER NOT NULL
);
CREATE INDEX idx_agent_sign_in_status ON agent_sign_in_requests (status, expires_at);
CREATE INDEX idx_agent_sign_in_ip ON agent_sign_in_requests (ip_key, created_at);
