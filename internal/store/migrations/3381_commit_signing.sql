-- Per-app signed-commit policy: deploy only commits signed by an allowed key. Off by default.
CREATE TABLE app_commit_signing (
    app_name     TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    required     INTEGER NOT NULL DEFAULT 0,
    allowed_keys TEXT NOT NULL DEFAULT '[]',
    updated_at   TEXT NOT NULL
);
