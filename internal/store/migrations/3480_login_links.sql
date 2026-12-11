-- One-time dashboard login links; only the token hash is stored.
CREATE TABLE login_links (
    id TEXT PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    user_id TEXT NOT NULL,
    minted_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at TEXT,
    revoked_at TEXT,
    session_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_login_links_user ON login_links (user_id);
CREATE INDEX idx_login_links_session ON login_links (session_id);
