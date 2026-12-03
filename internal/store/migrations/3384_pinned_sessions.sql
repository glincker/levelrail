-- Sessions minted from an API token session link, so they survive a restart.
-- The cookie value is stored only as a hash; the origin token is checked live on every request.
CREATE TABLE pinned_sessions (
    token_hash   TEXT PRIMARY KEY,
    principal_id TEXT NOT NULL,
    abilities    TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);
CREATE INDEX pinned_sessions_principal ON pinned_sessions(principal_id);
