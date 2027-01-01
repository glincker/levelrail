-- Signed webhooks kept on disk until an operator sends them to the app.
CREATE TABLE webhook_inbox_hooks (
    id          TEXT PRIMARY KEY,
    app_name    TEXT NOT NULL,
    incarnation TEXT NOT NULL,
    name        TEXT NOT NULL,
    mode        TEXT NOT NULL,
    target_path TEXT NOT NULL,
    token_hash  TEXT NOT NULL,
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    UNIQUE (app_name, incarnation, name)
);

-- size sits before body so that summing it never reads body pages.
CREATE TABLE webhook_inbox_deliveries (
    id           TEXT PRIMARY KEY,
    hook_id      TEXT NOT NULL,
    app_name     TEXT NOT NULL,
    incarnation  TEXT NOT NULL,
    dedupe_key   TEXT NOT NULL,
    status       TEXT NOT NULL,
    size         INTEGER NOT NULL,
    attempts     INTEGER NOT NULL DEFAULT 0,
    last_status  INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    received_at  INTEGER NOT NULL,
    delivered_at INTEGER NOT NULL DEFAULT 0,
    headers      TEXT NOT NULL,
    body         BLOB NOT NULL,
    UNIQUE (hook_id, dedupe_key)
);

CREATE INDEX idx_webhook_inbox_deliveries_app ON webhook_inbox_deliveries (app_name, status, size);
CREATE INDEX idx_webhook_inbox_deliveries_hook ON webhook_inbox_deliveries (hook_id, received_at);
