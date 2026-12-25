-- One sign-in per error tracking or analytics server, shared by many apps. The API key is not here: it is sealed under TrackingConnectionSecretsKey(id).
CREATE TABLE tracking_connections (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    provider        TEXT NOT NULL,
    base_url        TEXT NOT NULL,
    org             TEXT NOT NULL DEFAULT '',
    team            TEXT NOT NULL DEFAULT '',
    shared          INTEGER NOT NULL DEFAULT 0,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    last_checked_at TEXT NOT NULL DEFAULT '',
    last_error      TEXT NOT NULL DEFAULT '',
    -- Failed passes in a row, and the unix milliseconds before which the server is left alone.
    outages         INTEGER NOT NULL DEFAULT 0,
    retry_at        INTEGER NOT NULL DEFAULT 0
);

-- attachment_id is NULL when the provider sets no variable, as with deploy annotations only. A connection in use cannot be deleted.
CREATE TABLE app_tracking_links (
    id               TEXT PRIMARY KEY,
    service_name     TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    connection_id    TEXT NOT NULL REFERENCES tracking_connections(id) ON DELETE RESTRICT,
    attachment_id    TEXT REFERENCES app_integrations(id) ON DELETE CASCADE,
    project_id       TEXT NOT NULL DEFAULT '',
    project_slug     TEXT NOT NULL DEFAULT '',
    project_name     TEXT NOT NULL DEFAULT '',
    project_url      TEXT NOT NULL DEFAULT '',
    event_checked_at TEXT NOT NULL DEFAULT '',
    event_error      TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    UNIQUE (service_name, connection_id)
);
CREATE INDEX idx_app_tracking_links_connection ON app_tracking_links(connection_id);
CREATE INDEX idx_app_tracking_links_attachment ON app_tracking_links(attachment_id);

-- The project created for an app, kept after a failed attach or a detach so the next attach uses it again.
CREATE TABLE tracking_projects (
    service_name  TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    connection_id TEXT NOT NULL REFERENCES tracking_connections(id) ON DELETE CASCADE,
    tried_at      INTEGER NOT NULL,
    project_id    TEXT NOT NULL DEFAULT '',
    project_slug  TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (service_name, connection_id)
);
CREATE INDEX idx_tracking_projects_connection ON tracking_projects(connection_id);

-- status is claimed until claimed_until while a control plane sends the mark; both times are unix milliseconds.
-- new_errors stays -1 until the provider answered, so "not known" never reads as "no errors".
CREATE TABLE tracking_releases (
    link_id     TEXT NOT NULL REFERENCES app_tracking_links(id) ON DELETE CASCADE,
    deploy_id   TEXT NOT NULL,
    version     TEXT NOT NULL,
    status      TEXT NOT NULL,
    error       TEXT NOT NULL DEFAULT '',
    attempts    INTEGER NOT NULL DEFAULT 0,
    new_errors  INTEGER NOT NULL DEFAULT -1,
    finished_at TEXT NOT NULL,
    checked_at  TEXT NOT NULL DEFAULT '',
    claimed_until   INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (link_id, deploy_id)
);
