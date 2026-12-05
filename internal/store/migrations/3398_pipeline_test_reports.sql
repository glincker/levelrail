-- Parsed test report of a pipeline job; failures_json holds redacted failed cases only.
CREATE TABLE pipeline_test_reports (
	run_id        TEXT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
	job_key       TEXT NOT NULL,
	files         INTEGER NOT NULL DEFAULT 0,
	total         INTEGER NOT NULL DEFAULT 0,
	failed        INTEGER NOT NULL DEFAULT 0,
	errored       INTEGER NOT NULL DEFAULT 0,
	skipped       INTEGER NOT NULL DEFAULT 0,
	duration_ms   INTEGER NOT NULL DEFAULT 0,
	truncated     INTEGER NOT NULL DEFAULT 0,
	failures_json TEXT NOT NULL DEFAULT '[]',
	warnings_json TEXT NOT NULL DEFAULT '[]',
	created_at    TEXT NOT NULL,
	PRIMARY KEY (run_id, job_key)
);
