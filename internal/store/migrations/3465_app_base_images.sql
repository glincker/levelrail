-- Base images each app's newest Dockerfile build used, and what their tags point at now.
CREATE TABLE app_base_images (
	app_name       TEXT NOT NULL,
	ref            TEXT NOT NULL,
	digest         TEXT NOT NULL,
	image          TEXT NOT NULL,
	attempt_id     TEXT NOT NULL DEFAULT '',
	commit_sha     TEXT NOT NULL DEFAULT '',
	recorded_at    TEXT NOT NULL,
	latest_digest  TEXT NOT NULL DEFAULT '',
	checked_at     TEXT NOT NULL DEFAULT '',
	check_error    TEXT NOT NULL DEFAULT '',
	scanned_digest TEXT NOT NULL DEFAULT '',
	old_counts     TEXT NOT NULL DEFAULT '',
	new_counts     TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (app_name, ref)
);
