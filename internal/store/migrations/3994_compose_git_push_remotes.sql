-- The git push remote of a compose app, which has no row in desired_services. It goes away with the app,
-- so a later stack of the same name never accepts the old token.
CREATE TABLE compose_git_push_remotes (
    app_id           TEXT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    token_hash       TEXT NOT NULL,
    branch           TEXT NOT NULL DEFAULT 'main',
    created_at       TEXT NOT NULL,
    rotated_at       TEXT NOT NULL DEFAULT '',
    last_push_at     TEXT NOT NULL DEFAULT '',
    last_push_commit TEXT NOT NULL DEFAULT '',
    last_push_result TEXT NOT NULL DEFAULT ''
);
