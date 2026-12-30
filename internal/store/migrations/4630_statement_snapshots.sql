-- Statement counters of a linked database taken when a deploy started.
CREATE TABLE statement_snapshots (
	deploy_attempt_id TEXT NOT NULL,
	app_name TEXT NOT NULL,
	database_name TEXT NOT NULL,
	captured_at TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	stats_reset TEXT NOT NULL DEFAULT '',
	truncated INTEGER NOT NULL DEFAULT 0,
	statements TEXT NOT NULL DEFAULT '[]',
	PRIMARY KEY (deploy_attempt_id, database_name)
);
CREATE INDEX statement_snapshots_app ON statement_snapshots (app_name, database_name, captured_at);
