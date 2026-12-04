-- Per test history of a pipeline: one identity row per test and one result row per test and run.
CREATE TABLE pipeline_tests (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	pipeline_id TEXT NOT NULL REFERENCES pipelines(id) ON DELETE CASCADE,
	job_key     TEXT NOT NULL,
	suite       TEXT NOT NULL DEFAULT '',
	class       TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL,
	UNIQUE (pipeline_id, job_key, suite, class, name)
);

CREATE TABLE pipeline_test_results (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	test_id     INTEGER NOT NULL REFERENCES pipeline_tests(id) ON DELETE CASCADE,
	pipeline_id TEXT NOT NULL,
	run_id      TEXT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
	status      TEXT NOT NULL,
	mixed       INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at  TEXT NOT NULL,
	UNIQUE (test_id, run_id)
);

CREATE INDEX idx_pipeline_test_results_pipeline ON pipeline_test_results (pipeline_id, test_id);
CREATE INDEX idx_pipeline_test_results_run ON pipeline_test_results (run_id);
