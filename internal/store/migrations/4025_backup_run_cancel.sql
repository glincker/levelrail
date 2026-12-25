-- When a person canceled a backup, restore or drill. The stored status stays
-- 'failed' (the CHECK constraints allow no other word) and reads turn it into canceled.
ALTER TABLE backup_history ADD COLUMN canceled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE restore_history ADD COLUMN canceled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE backup_drills ADD COLUMN canceled_at TEXT NOT NULL DEFAULT '';
