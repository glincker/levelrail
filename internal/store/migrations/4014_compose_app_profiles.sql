-- The compose profiles a repository deploy of a compose app enables. It goes away with the app.
-- updated_by_user_id is the user who last changed them, or token:<id> for a token without an owner.
CREATE TABLE compose_app_profiles (
    app_id             TEXT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    profiles           TEXT NOT NULL,
    updated_by_user_id TEXT NOT NULL DEFAULT '',
    updated_at         TEXT NOT NULL
);
-- Who last changed which compose file a repository deploy reads. It outlives a disconnect of the repository.
CREATE TABLE compose_app_path_changes (
    app_id             TEXT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    updated_by_user_id TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);
-- The repository file a revision came from, empty for a pasted file and for older rows.
ALTER TABLE compose_revisions ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
