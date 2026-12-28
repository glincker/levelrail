-- One-time links that let someone send secret values into an app. Only the token hash is stored; no value ever.
CREATE TABLE secret_requests (
    id          TEXT PRIMARY KEY,
    token_hash  TEXT NOT NULL UNIQUE,
    app_name    TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    fields      TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    owner_type  TEXT NOT NULL,
    owner_id    TEXT NOT NULL,
    owner_name  TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    used_at     INTEGER
);
CREATE INDEX secret_requests_app ON secret_requests(app_name, created_at);
