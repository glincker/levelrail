-- One row per outbound webhook HTTP attempt (digest and size only, never the payload or a secret).
CREATE TABLE webhook_delivery_attempts (
    id             TEXT PRIMARY KEY,
    kind           TEXT NOT NULL,
    target_id      TEXT NOT NULL,
    delivery_id    TEXT NOT NULL,
    event          TEXT NOT NULL,
    attempt        INTEGER NOT NULL,
    status_code    INTEGER NOT NULL DEFAULT 0,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    error          TEXT NOT NULL DEFAULT '',
    payload_sha256 TEXT NOT NULL DEFAULT '',
    payload_bytes  INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL
);
CREATE INDEX webhook_delivery_attempts_target ON webhook_delivery_attempts (target_id, created_at DESC);
