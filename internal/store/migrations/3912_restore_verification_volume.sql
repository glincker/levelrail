-- Volume restore reports get their own fields instead of reusing the database probe columns. Old rows read as database reports.
ALTER TABLE restore_verifications ADD COLUMN kind TEXT NOT NULL DEFAULT 'database';
ALTER TABLE restore_verifications ADD COLUMN file_count INTEGER NOT NULL DEFAULT -1;
ALTER TABLE restore_verifications ADD COLUMN total_bytes INTEGER NOT NULL DEFAULT -1;
ALTER TABLE restore_verifications ADD COLUMN not_inspected INTEGER NOT NULL DEFAULT 0;
