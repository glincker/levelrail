-- Signed webhooks per storage bucket for object created and deleted events, plus the delivery outbox and log.
CREATE TABLE bucket_webhooks (
    id           TEXT PRIMARY KEY,
    bucket_id    TEXT NOT NULL,
    url          TEXT NOT NULL,
    events       TEXT NOT NULL DEFAULT '',
    key_prefix   TEXT NOT NULL DEFAULT '',
    secret_plain TEXT NOT NULL DEFAULT '',
    sealed       INTEGER NOT NULL DEFAULT 0,
    created_at   TEXT NOT NULL
);
CREATE INDEX bucket_webhooks_bucket ON bucket_webhooks (bucket_id);

CREATE TABLE bucket_webhook_deliveries (
    id              TEXT PRIMARY KEY,
    webhook_id      TEXT NOT NULL,
    event_id        TEXT NOT NULL,
    event_type      TEXT NOT NULL,
    payload         TEXT NOT NULL,
    state           TEXT NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT NOT NULL,
    last_status     INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    delivered_at    TEXT,
    UNIQUE (webhook_id, event_id)
);
CREATE INDEX bucket_webhook_deliveries_due ON bucket_webhook_deliveries (state, next_attempt_at);
