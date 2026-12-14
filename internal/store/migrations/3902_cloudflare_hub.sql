-- One Cloudflare API token connection. The token itself lives in the secrets manager; this row
-- holds only the reference and what the last check found out about it. Metadata only, never a value.
CREATE TABLE cloudflare_hub (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    secret_ref TEXT NOT NULL,
    token_type TEXT NOT NULL DEFAULT 'user' CHECK (token_type IN ('user', 'account')),
    account_id TEXT NOT NULL DEFAULT '',
    last_check TEXT NOT NULL DEFAULT '{}',
    checked_at TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL DEFAULT '',
    not_before TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
