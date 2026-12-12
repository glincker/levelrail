-- One restore point per project: the deploy, database backups and volume backups taken together.
-- Rows hold ids and statuses only, never secret values.
CREATE TABLE project_restore_points (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	restored_at TEXT NOT NULL DEFAULT '',
	restore_status TEXT NOT NULL DEFAULT '',
	restore_error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_project_restore_points_project ON project_restore_points (project_id, created_at);

CREATE TABLE project_restore_point_items (
	point_id TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('app', 'database', 'volume')),
	name TEXT NOT NULL,
	volume TEXT NOT NULL DEFAULT '',
	deploy_id TEXT NOT NULL DEFAULT '',
	backup_history_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	restore_status TEXT NOT NULL DEFAULT '',
	restore_error TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (point_id, kind, name, volume)
);
