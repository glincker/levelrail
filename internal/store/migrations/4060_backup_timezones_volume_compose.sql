-- Time zone each volume and compose backup cron is read in; empty keeps the old UTC behaviour.
ALTER TABLE service_volume_backups ADD COLUMN backup_timezone TEXT NOT NULL DEFAULT '';
ALTER TABLE compose_service_backups ADD COLUMN backup_timezone TEXT NOT NULL DEFAULT '';
