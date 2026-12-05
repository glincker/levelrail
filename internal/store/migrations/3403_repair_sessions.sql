-- Repair sessions for failed deploys. data is the session document, which holds no secret values or log lines.
CREATE TABLE repair_sessions (
	id         TEXT PRIMARY KEY,
	app        TEXT NOT NULL,
	status     TEXT NOT NULL,
	rev        INTEGER NOT NULL DEFAULT 1,
	data       TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX idx_repair_sessions_app ON repair_sessions (app, created_at);
