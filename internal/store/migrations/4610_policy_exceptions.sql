-- A time boxed waiver of one deploy policy rule for one app.
CREATE TABLE policy_exceptions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	app_name TEXT NOT NULL,
	rule TEXT NOT NULL,
	reason TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE INDEX policy_exceptions_app ON policy_exceptions (app_name);
