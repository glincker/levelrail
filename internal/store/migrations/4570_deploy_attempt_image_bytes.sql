-- Image size of each deploy; 0 means unknown.
ALTER TABLE deploy_attempts ADD COLUMN image_bytes INTEGER NOT NULL DEFAULT 0;
