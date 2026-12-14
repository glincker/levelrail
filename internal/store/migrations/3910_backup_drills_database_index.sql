-- Latest-drill-per-database lookups filtered on database_name with no supporting index.
CREATE INDEX IF NOT EXISTS idx_backup_drills_database_started ON backup_drills (database_name, started_at DESC);
