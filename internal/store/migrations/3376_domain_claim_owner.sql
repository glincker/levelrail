-- Team that claimed each app domain, so a claim can be checked against the
-- team holding a wildcard above it and a released name can be held for its team.
ALTER TABLE service_domains ADD COLUMN team_id TEXT;

-- One statement with a primary key lookup per row; rows whose app is gone stay NULL.
UPDATE service_domains SET team_id = (
    SELECT COALESCE(p.org_id, 'org_default')
    FROM desired_services r LEFT JOIN projects p ON p.id = r.project_id
    WHERE r.name = service_domains.service_name
) WHERE team_id IS NULL;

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
