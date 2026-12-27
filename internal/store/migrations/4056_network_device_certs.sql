-- The certificate the last check saw on a device. Empty when it serves no TLS.
ALTER TABLE network_devices ADD COLUMN cert_expires_at  TEXT NOT NULL DEFAULT '';
ALTER TABLE network_devices ADD COLUMN cert_subject     TEXT NOT NULL DEFAULT '';
ALTER TABLE network_devices ADD COLUMN cert_issuer      TEXT NOT NULL DEFAULT '';
ALTER TABLE network_devices ADD COLUMN cert_fingerprint TEXT NOT NULL DEFAULT '';
