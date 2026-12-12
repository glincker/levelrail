-- Restore point items may now carry the env revision of an app; the old check rejected that kind.
CREATE TABLE project_restore_point_items_new (
	point_id TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('app', 'database', 'volume', 'env')),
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
INSERT INTO project_restore_point_items_new SELECT point_id, kind, name, volume, deploy_id, backup_history_id, status, error, restore_status, restore_error FROM project_restore_point_items;
DROP TABLE project_restore_point_items; -- compat-break: rebuilt with every row to widen the kind check
ALTER TABLE project_restore_point_items_new RENAME TO project_restore_point_items;
