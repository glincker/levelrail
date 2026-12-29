-- Running backups are polled and are almost always a handful of rows.
CREATE INDEX IF NOT EXISTS idx_backup_history_running ON backup_history (started_at) WHERE status = 'running';
