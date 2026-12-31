-- Indexes for history reads and cleanup that otherwise scan tables which grow daily.
CREATE INDEX IF NOT EXISTS idx_backup_history_target ON backup_history (target_id);
-- Partial so it never competes with the database_name index on queries that bind status.
CREATE INDEX IF NOT EXISTS idx_backup_history_failed ON backup_history (started_at) WHERE status = 'failed';
CREATE INDEX IF NOT EXISTS idx_backup_history_object_key ON backup_history (object_key);
CREATE INDEX IF NOT EXISTS idx_probe_attempts_probed ON probe_attempts (probed_at);
CREATE INDEX IF NOT EXISTS idx_node_status_events_created ON node_status_events (created_at);
CREATE INDEX IF NOT EXISTS idx_app_events_created ON app_events (created_at);
