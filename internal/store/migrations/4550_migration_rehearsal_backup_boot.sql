-- A rehearsal on a restored backup records which backup it used and what the booted release answered.
ALTER TABLE migration_rehearsals ADD COLUMN backup_id TEXT NOT NULL DEFAULT '';
ALTER TABLE migration_rehearsals ADD COLUMN backup_started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE migration_rehearsals ADD COLUMN health TEXT NOT NULL DEFAULT '';
