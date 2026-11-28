-- Freshness of the last security-signed feed, kept apart from the low tier
-- timestamps so a low-only feed cannot make a stale security cache look fresh.
ALTER TABLE announcement_feed_state ADD COLUMN security_expires_at TEXT NOT NULL DEFAULT '';
ALTER TABLE announcement_feed_state ADD COLUMN security_verified_at TEXT NOT NULL DEFAULT '';
UPDATE announcement_feed_state SET security_expires_at = expires_at, security_verified_at = verified_at WHERE id = 1;
