-- MongoDB oplog capture, off while the target is empty.
ALTER TABLE desired_databases ADD COLUMN oplog_target_id TEXT NOT NULL DEFAULT '';
ALTER TABLE desired_databases ADD COLUMN oplog_enabled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE desired_databases ADD COLUMN oplog_retention_days INTEGER NOT NULL DEFAULT 0;
