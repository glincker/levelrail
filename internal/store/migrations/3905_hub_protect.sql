-- Protect plans and their rollouts for provider hubs (Cloudflare first). A plan lists steps computed from read-only state;
-- a rollout tracks one applied plan. Only step metadata is stored here, never a token or a secret value.
CREATE TABLE hub_protect_plans (
    id         TEXT PRIMARY KEY,
    org_id     TEXT NOT NULL,
    provider   TEXT NOT NULL,
    target     TEXT NOT NULL CHECK (target IN ('dashboard', 'app')),
    app        TEXT NOT NULL DEFAULT '',
    hostname   TEXT NOT NULL,
    zone       TEXT NOT NULL,
    steps      TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE INDEX hub_protect_plans_org ON hub_protect_plans (org_id, provider, created_at);

CREATE TABLE hub_protect_rollouts (
    id           TEXT PRIMARY KEY,
    org_id       TEXT NOT NULL,
    provider     TEXT NOT NULL,
    plan_id      TEXT NOT NULL,
    state        TEXT NOT NULL,
    hostname     TEXT NOT NULL,
    steps        TEXT NOT NULL DEFAULT '[]',
    expires_at   TEXT NOT NULL DEFAULT '',
    confirmed_at TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX hub_protect_rollouts_org ON hub_protect_rollouts (org_id, provider, hostname, updated_at);
