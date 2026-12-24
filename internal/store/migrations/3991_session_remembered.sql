-- Marks a session signed in with "Keep me signed in", which gets the longer sessions.remember_days lifetime.
ALTER TABLE session_activity ADD COLUMN remembered INTEGER NOT NULL DEFAULT 0;

-- Idle time was only tracked here for teams with an idle rule. Copy the sign-in library's own last use
-- once, so sessions in use during the upgrade are not ended as idle.
INSERT INTO session_activity (session_id, user_id, last_seen_at)
SELECT s.id, m.legacy_id, MAX(s.last_seen_at, s.created_at) / 1000000
FROM theauth_sessions s JOIN authengine_user_map m ON m.engine_id = s.user_id
WHERE s.revoked_at IS NULL AND s.expires_at > CAST(strftime('%s', 'now') AS INTEGER) * 1000000
ON CONFLICT (session_id) DO UPDATE SET last_seen_at = MAX(session_activity.last_seen_at, excluded.last_seen_at);
