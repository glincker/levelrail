-- Short-interval SQLite copies, off until turned on per volume.
ALTER TABLE service_volume_backups ADD COLUMN continuous INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_volume_backups ADD COLUMN continuous_last_at TEXT NOT NULL DEFAULT '';
ALTER TABLE service_volume_backups ADD COLUMN continuous_last_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE service_volume_backups ADD COLUMN continuous_last_error TEXT NOT NULL DEFAULT '';
