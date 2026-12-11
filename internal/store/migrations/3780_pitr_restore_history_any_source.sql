-- MongoDB point in time restores start from a logical backup (backup_history),
-- so the source id can no longer reference base_backup_history only.
CREATE TABLE pitr_restore_history_new (
	id TEXT PRIMARY KEY,
	database_name TEXT NOT NULL,
	base_backup_history_id TEXT NOT NULL,
	target_timestamp TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
	error TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT ''
);
INSERT INTO pitr_restore_history_new (id, database_name, base_backup_history_id, target_timestamp, status, error, started_at, finished_at)
SELECT id, database_name, base_backup_history_id, target_timestamp, status, error, started_at, finished_at FROM pitr_restore_history;
DROP TABLE pitr_restore_history; -- compat-break: rebuilt with every row to drop the base backup foreign key
ALTER TABLE pitr_restore_history_new RENAME TO pitr_restore_history;
CREATE INDEX idx_pitr_restore_history_database_started ON pitr_restore_history(database_name, started_at DESC);
