-- A mute is keyed by the test's names, not its history id, which pruning can drop and reissue.
CREATE TABLE pipeline_test_mutes (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	pipeline_id TEXT NOT NULL REFERENCES pipelines(id) ON DELETE CASCADE,
	job_key     TEXT NOT NULL,
	suite       TEXT NOT NULL DEFAULT '',
	class       TEXT NOT NULL DEFAULT '',
	name        TEXT NOT NULL,
	reason      TEXT NOT NULL,
	created_by  TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL,
	expires_at  TEXT NOT NULL,
	UNIQUE (pipeline_id, job_key, suite, class, name)
);

ALTER TABLE pipeline_test_reports ADD COLUMN muted_json TEXT NOT NULL DEFAULT '';
