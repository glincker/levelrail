-- Saved Cloudflare hub activity filters, private to the user who made them.
CREATE TABLE cloudflare_activity_filters (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL,
    name       TEXT NOT NULL,
    query      TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);
CREATE INDEX cloudflare_activity_filters_user ON cloudflare_activity_filters (user_id, created_at);
