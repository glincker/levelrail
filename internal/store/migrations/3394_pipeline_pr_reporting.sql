-- Links a run to its pull request and remembers what was already reported to the forge.
ALTER TABLE pipeline_runs ADD COLUMN pr_number INTEGER NOT NULL DEFAULT 0;
CREATE TABLE pipeline_run_checks (
	run_id      TEXT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
	job_key     TEXT NOT NULL,
	check_id    INTEGER NOT NULL,
	fingerprint TEXT NOT NULL,
	PRIMARY KEY (run_id, job_key)
);
CREATE TABLE pipeline_pr_comments (
	app_name    TEXT NOT NULL,
	pr_number   INTEGER NOT NULL,
	comment_id  INTEGER NOT NULL,
	fingerprint TEXT NOT NULL,
	PRIMARY KEY (app_name, pr_number)
);
-- Only the hash of a status link token is stored.
CREATE TABLE pipeline_status_links (
	token_hash TEXT PRIMARY KEY,
	run_id     TEXT NOT NULL REFERENCES pipeline_runs(id) ON DELETE CASCADE,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	revoked_at TEXT
);
CREATE INDEX pipeline_status_links_run ON pipeline_status_links(run_id);
