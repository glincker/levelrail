-- Short-lived sandboxes: a cloned environment or app with a git ref
-- override, an owner and an expiry. apps and urls are JSON arrays.
CREATE TABLE IF NOT EXISTS sandboxes (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL DEFAULT 'sandbox',
    owner_type TEXT NOT NULL DEFAULT '',
    owner_id TEXT NOT NULL DEFAULT '',
    owner_name TEXT NOT NULL DEFAULT '',
    project_id TEXT NOT NULL DEFAULT '',
    environment_id TEXT NOT NULL DEFAULT '',
    source_environment_id TEXT NOT NULL DEFAULT '',
    source_app TEXT NOT NULL DEFAULT '',
    ref TEXT NOT NULL DEFAULT '',
    apps TEXT NOT NULL DEFAULT '[]',
    urls TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'active',
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sandboxes_expires ON sandboxes (expires_at);
CREATE INDEX IF NOT EXISTS idx_sandboxes_owner ON sandboxes (owner_type, owner_id);
