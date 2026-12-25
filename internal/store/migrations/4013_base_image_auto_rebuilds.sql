-- Per-app opt-in for rebuilding on a fixed base image, plus the last automatic
-- rebuild so its health check and rollback survive a restart. No row means off.
CREATE TABLE base_image_auto_rebuilds (
	app_name            TEXT PRIMARY KEY,
	enabled             INTEGER NOT NULL DEFAULT 0,
	status              TEXT NOT NULL DEFAULT '',
	reason              TEXT NOT NULL DEFAULT '',
	target              TEXT NOT NULL DEFAULT '',
	attempt_id          TEXT NOT NULL DEFAULT '',
	rollback_attempt_id TEXT NOT NULL DEFAULT '',
	started_at          TEXT NOT NULL DEFAULT '',
	verify_until        TEXT NOT NULL DEFAULT '',
	finished_at         TEXT NOT NULL DEFAULT ''
);
