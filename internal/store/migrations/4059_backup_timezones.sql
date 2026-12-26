-- Time zone each backup cron is read in; empty keeps the old UTC behaviour.
ALTER TABLE desired_databases ADD COLUMN backup_timezone TEXT NOT NULL DEFAULT '';
