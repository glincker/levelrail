-- Paths a volume backup leaves out, one per line. Each backup keeps the list it
-- was taken with, so a restore can say what is missing from it.
ALTER TABLE volume_backup_policies ADD COLUMN excludes TEXT NOT NULL DEFAULT '';
ALTER TABLE backup_history ADD COLUMN excludes TEXT NOT NULL DEFAULT '';
