-- One-time secret shares. Only a SHA-256 of the link token is kept, and the value is
-- ciphertext that is deleted on its first read or at expiry.
CREATE TABLE secret_shares (
    id TEXT PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    ciphertext BLOB NOT NULL,
    owner_type TEXT NOT NULL,
    owner_id TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT '',
    -- Unix nanoseconds, so expiry compares numerically and never by string width.
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX secret_shares_owner ON secret_shares (owner_type, owner_id);
CREATE INDEX secret_shares_expires ON secret_shares (expires_at);
