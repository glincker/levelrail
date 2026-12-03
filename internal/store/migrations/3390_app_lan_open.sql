-- Temporary "open on my network" exposure per app: what to restore and when.
CREATE TABLE app_lan_open (
    app_name          TEXT PRIMARY KEY,
    incarnation       TEXT NOT NULL DEFAULT '',
    opened_at         TEXT NOT NULL,
    expires_at        TEXT NOT NULL,
    opened_by         TEXT NOT NULL DEFAULT '',
    bind_address      TEXT NOT NULL,
    host_port         INTEGER NOT NULL,
    rule_id           TEXT NOT NULL DEFAULT '',
    prev_bind_address TEXT NOT NULL DEFAULT '',
    prev_host_port    INTEGER NOT NULL DEFAULT 0,
    prev_published    TEXT NOT NULL DEFAULT '[]'
);
