-- Time-boxed role grants: the user holds a role until expires_at, then returns to prior_role_id.
CREATE TABLE role_grants (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id       TEXT NOT NULL,
    prior_role_id TEXT NOT NULL,
    granted_by    TEXT NOT NULL,
    expires_at    TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    ended_at      TEXT,
    end_reason    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX role_grants_active ON role_grants(user_id) WHERE ended_at IS NULL;
