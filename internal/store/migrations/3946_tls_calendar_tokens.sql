-- Feed tokens for the certificate expiry calendar; only the token hash is stored.
CREATE TABLE tls_calendar_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    scope        TEXT NOT NULL CHECK (scope IN ('names', 'counts')),
    created_at   TEXT NOT NULL,
    created_by   TEXT NOT NULL DEFAULT '',
    last_used_at TEXT NOT NULL DEFAULT '',
    revoked_at   TEXT NOT NULL DEFAULT ''
);

-- When the weekly digest last went out, one row, so a restart never repeats it.
CREATE TABLE tls_digest_state (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    last_sent_at TEXT NOT NULL
);
