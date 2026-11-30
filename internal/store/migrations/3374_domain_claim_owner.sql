-- Team that claimed each app domain. NULL on rows claimed before this column
-- existed, which keeps today's first come first served behaviour for them.
ALTER TABLE service_domains ADD COLUMN team_id TEXT;

-- A name released by a team, held for that team for a short window so
-- another team cannot pick it up while its DNS still points here.
CREATE TABLE IF NOT EXISTS released_domains (
    domain      TEXT PRIMARY KEY,
    team_id     TEXT NOT NULL,
    released_at INTEGER NOT NULL
);

-- A trigger also covers the cascade when the whole app is deleted.
CREATE TRIGGER IF NOT EXISTS service_domains_release_hold
AFTER DELETE ON service_domains
WHEN OLD.team_id IS NOT NULL
BEGIN
    INSERT OR REPLACE INTO released_domains (domain, team_id, released_at)
    VALUES (OLD.domain, OLD.team_id, CAST(strftime('%s', 'now') AS INTEGER));
END;
