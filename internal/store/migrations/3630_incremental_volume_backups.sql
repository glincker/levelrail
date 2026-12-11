-- Opt-in per target: new volume backups go to a restic repository instead of a full tar.
ALTER TABLE backup_targets ADD COLUMN incremental_volumes INTEGER NOT NULL DEFAULT 0;
