-- Read-only share links to one deploy log. Only the hash of the token is stored.
CREATE TABLE deploy_log_shares (
	id              TEXT PRIMARY KEY,
	token_hash      TEXT NOT NULL UNIQUE,
	app_name        TEXT NOT NULL,
	deploy_id       TEXT NOT NULL,
	created_by      TEXT NOT NULL,
	created_at      TEXT NOT NULL,
	expires_at      TEXT NOT NULL,
	revoked_at      TEXT,
	view_count      INTEGER NOT NULL DEFAULT 0,
	last_viewed_at  TEXT,
	last_audited_at TEXT NOT NULL DEFAULT '',
	app_incarnation TEXT NOT NULL DEFAULT ''
);
CREATE INDEX deploy_log_shares_app ON deploy_log_shares(app_name);
