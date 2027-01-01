-- Hand configured proxy that passed a check from this server.
ALTER TABLE proxy_integration_settings ADD COLUMN manual_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE proxy_integration_settings ADD COLUMN manual_address TEXT NOT NULL DEFAULT '';
ALTER TABLE proxy_integration_settings ADD COLUMN manual_checked_at TEXT NOT NULL DEFAULT '';
