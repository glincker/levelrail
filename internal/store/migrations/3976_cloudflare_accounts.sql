-- Named Cloudflare accounts. Each token lives in the secrets manager; a row holds only its
-- reference and the last check, never a value. The id 'primary' is the first account.
-- cloudflare_hub stays as a frozen, unused copy so the previous release still starts on this file.
CREATE TABLE cloudflare_accounts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL COLLATE NOCASE UNIQUE,
    secret_ref TEXT NOT NULL,
    token_type TEXT NOT NULL DEFAULT 'user' CHECK (token_type IN ('user', 'account')),
    account_id TEXT NOT NULL DEFAULT '',
    last_check TEXT NOT NULL DEFAULT '{}',
    checked_at TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL DEFAULT '',
    not_before TEXT NOT NULL DEFAULT '',
    -- Empty until the zones were listed with the current token.
    zones_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- Which zones each account sees, so an account is picked by domain.
CREATE TABLE cloudflare_account_zones (
    account TEXT NOT NULL REFERENCES cloudflare_accounts(id) ON DELETE CASCADE,
    zone TEXT NOT NULL,
    PRIMARY KEY (account, zone)
);

INSERT INTO cloudflare_accounts (id, name, secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at, updated_at)
SELECT 'primary', 'Cloudflare', secret_ref, token_type, account_id, last_check, checked_at, expires_at, not_before, created_at, updated_at
FROM cloudflare_hub WHERE id = 1;
