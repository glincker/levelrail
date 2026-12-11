-- Invitations to one signed-in app. Only token hashes are stored.
CREATE TABLE app_guest_links (
    id           TEXT PRIMARY KEY,
    app          TEXT NOT NULL,
    label        TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    created_by   TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    revoked_at   TEXT NOT NULL DEFAULT '',
    last_used_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX app_guest_links_app ON app_guest_links (app);

CREATE TABLE app_guest_sessions (
    token_hash TEXT PRIMARY KEY,
    link_id    TEXT NOT NULL,
    domain     TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE INDEX app_guest_sessions_link ON app_guest_sessions (link_id);

CREATE TRIGGER app_guest_links_forget AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_guest_sessions WHERE link_id IN (SELECT id FROM app_guest_links WHERE app = OLD.name);
    DELETE FROM app_guest_links WHERE app = OLD.name;
END;
