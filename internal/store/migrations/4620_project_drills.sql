-- Project recovery drills: each run, its per resource results and an optional schedule.
CREATE TABLE project_drills (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	status TEXT NOT NULL,
	trigger_kind TEXT NOT NULL,
	started_by TEXT NOT NULL,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT ''
);
-- One drill at a time on this server, also across a restart.
CREATE UNIQUE INDEX project_drills_one_running ON project_drills (status) WHERE status = 'running';
CREATE INDEX project_drills_project ON project_drills (project_id, started_at);

CREATE TABLE project_drill_items (
	drill_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	method TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	reason_code TEXT NOT NULL DEFAULT '',
	run_id TEXT NOT NULL DEFAULT '',
	restore_ms INTEGER,
	start_ms INTEGER,
	backup_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (drill_id, seq)
);

CREATE TABLE project_drill_schedules (
	project_id TEXT PRIMARY KEY,
	every_hours INTEGER NOT NULL,
	principal_type TEXT NOT NULL,
	principal_id TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT ''
);
