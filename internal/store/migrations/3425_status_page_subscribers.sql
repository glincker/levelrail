-- Email subscribers of the public status page: pending until the emailed link is used, the token is stored hashed.
CREATE TABLE status_subscribers (
    id               TEXT PRIMARY KEY,
    email            TEXT NOT NULL UNIQUE,
    status           TEXT NOT NULL DEFAULT 'pending',
    token_hash       TEXT NOT NULL DEFAULT '',
    token_expires_at INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    confirmed_at     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_status_subscribers_token ON status_subscribers(token_hash);
