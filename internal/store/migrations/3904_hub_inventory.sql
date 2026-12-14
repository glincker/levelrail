-- Cached provider objects (Cloudflare and later hubs) per org, with who manages each one and whether it drifted from what
-- Levelrail last wrote. Only object metadata lives here, never a token or a secret value.
CREATE TABLE hub_inventory (
    org_id         TEXT NOT NULL,
    provider       TEXT NOT NULL,
    connection_id  TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL,
    external_id    TEXT NOT NULL,
    zone_id        TEXT NOT NULL DEFAULT '',
    name           TEXT NOT NULL DEFAULT '',
    data           TEXT NOT NULL DEFAULT '{}',
    etag           TEXT NOT NULL DEFAULT '',
    managed_by     TEXT NOT NULL DEFAULT 'external' CHECK (managed_by IN ('levelrail', 'external')),
    first_seen_at  TEXT NOT NULL,
    last_synced_at TEXT NOT NULL,
    drift_state    TEXT NOT NULL DEFAULT 'none' CHECK (drift_state IN ('none', 'changed', 'deleted', 'ignored')),
    drift_before   TEXT NOT NULL DEFAULT '',
    drift_after    TEXT NOT NULL DEFAULT '',
    UNIQUE (org_id, provider, kind, external_id)
);
CREATE INDEX hub_inventory_zone ON hub_inventory (org_id, provider, kind, zone_id);

-- One row per kind and sync; batch_id groups the kinds started together.
CREATE TABLE hub_sync_runs (
    id          TEXT PRIMARY KEY,
    batch_id    TEXT NOT NULL,
    org_id      TEXT NOT NULL,
    provider    TEXT NOT NULL,
    kind        TEXT NOT NULL,
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'success', 'partial', 'error')),
    counts      TEXT NOT NULL DEFAULT '{}',
    error       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX hub_sync_runs_org ON hub_sync_runs (org_id, provider, kind, started_at);

-- Objects Levelrail created or adopted, the second source of managed_by next to the marker.
CREATE TABLE hub_managed (
    org_id      TEXT NOT NULL,
    provider    TEXT NOT NULL,
    kind        TEXT NOT NULL,
    external_id TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    PRIMARY KEY (org_id, provider, kind, external_id)
);
