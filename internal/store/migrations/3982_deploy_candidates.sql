-- A new version that runs beside the live app on a private address until it is made live or discarded.
-- The row alone marks its service as gated and hidden, so it is written before the service exists.
CREATE TABLE deploy_candidates (
    id           TEXT PRIMARY KEY,
    app_name     TEXT NOT NULL UNIQUE,
    service_name TEXT NOT NULL UNIQUE,
    status       TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    image        TEXT NOT NULL DEFAULT '',
    image_id     TEXT NOT NULL DEFAULT '',
    git_ref      TEXT NOT NULL DEFAULT '',
    commit_sha   TEXT NOT NULL DEFAULT '',
    host         TEXT NOT NULL,
    base_image   TEXT NOT NULL DEFAULT '',
    config_hash  TEXT NOT NULL DEFAULT '',
    attempt_id   TEXT NOT NULL DEFAULT '',
    created_by   TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);
