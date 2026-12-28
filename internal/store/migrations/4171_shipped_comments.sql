-- Adds storage for shipped comments.
CREATE TABLE shipped_comments (
    app_name       TEXT PRIMARY KEY,
    last_deploy_id TEXT NOT NULL,
    last_numbers   TEXT NOT NULL
);
