-- Cloudflare hub grants held by teams. Not abilities: roles and tokens do not change, no rows means root only.
CREATE TABLE cloudflare_grants (
    id         TEXT PRIMARY KEY,
    org_id     TEXT NOT NULL,
    team_id    TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    scope      TEXT NOT NULL,
    actions    TEXT NOT NULL DEFAULT '[]',
    expires_at TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    UNIQUE (org_id, team_id, scope)
);
CREATE INDEX cloudflare_grants_team ON cloudflare_grants (org_id, team_id);

-- One group may put the user into several teams.
ALTER TABLE sso_group_role_mappings ADD COLUMN team_ids TEXT NOT NULL DEFAULT '[]';

-- Memberships a sign-in or directory push added through a mapping, so only those are ever removed again.
CREATE TABLE sso_mapped_memberships (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    team_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, team_id)
);
