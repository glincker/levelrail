-- A succeeded volume backup that held no files is labelled, so it never counts as recoverable data.
ALTER TABLE backup_history ADD COLUMN empty INTEGER NOT NULL DEFAULT 0;
UPDATE backup_history SET empty = 1
 WHERE resource_kind = 'volume' AND status = 'succeeded' AND manifest_digest != '' AND manifest_files = 0;
