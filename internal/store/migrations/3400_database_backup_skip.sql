-- Why the last scheduled backup was not attempted; empty once a run happens again.
ALTER TABLE desired_databases ADD COLUMN backup_skipped_at TEXT NOT NULL DEFAULT '';
ALTER TABLE desired_databases ADD COLUMN backup_skip_reason TEXT NOT NULL DEFAULT '';
