-- Promotion history per target environment: who promoted from where, the
-- image and digest each app had before and after, and whether it was undone.
-- apps is a JSON array of per-app records.
CREATE TABLE IF NOT EXISTS environment_promotions (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL DEFAULT '',
    from_environment_id TEXT NOT NULL DEFAULT '',
    to_environment_id TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL DEFAULT '',
    actor_id TEXT NOT NULL DEFAULT '',
    actor_name TEXT NOT NULL DEFAULT '',
    approval_id TEXT NOT NULL DEFAULT '',
    undo_of TEXT NOT NULL DEFAULT '',
    undone_by TEXT NOT NULL DEFAULT '',
    undone_at TEXT NOT NULL DEFAULT '',
    apps TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_environment_promotions_to_env ON environment_promotions (to_environment_id, created_at DESC, id DESC);
