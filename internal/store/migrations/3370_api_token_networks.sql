-- Optional per-token network allow-list (JSON array of CIDRs). No row means any address.
CREATE TABLE IF NOT EXISTS api_token_networks (
    token_id   TEXT PRIMARY KEY,
    networks   TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL
);
