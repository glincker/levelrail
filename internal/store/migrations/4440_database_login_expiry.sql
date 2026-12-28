-- When a temporary database login expired, so the sweeper disables it once.
ALTER TABLE database_access_users ADD COLUMN login_expired_at TEXT;
