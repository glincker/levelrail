-- Optional expiry date for an app secret, plus the smallest warning tier already alerted
-- so each threshold fires once per secret. Metadata only, never a value.
ALTER TABLE service_secret_values ADD COLUMN expires_at TEXT;
ALTER TABLE service_secret_values ADD COLUMN expiry_warned_days INTEGER;
CREATE INDEX service_secret_values_expires ON service_secret_values (expires_at) WHERE expires_at IS NOT NULL;
