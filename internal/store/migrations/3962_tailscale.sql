-- One Tailscale node per control plane; the auth key lives in the secrets store.
CREATE TABLE tailscale_settings (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    enabled  INTEGER NOT NULL DEFAULT 0,
    hostname TEXT NOT NULL DEFAULT '',
    tags     TEXT NOT NULL DEFAULT '',
    -- Set by a disconnect until the node is logged out and its state removed.
    cleanup  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO tailscale_settings (id) VALUES (1);

-- What the node serves; an empty app is the dashboard.
CREATE TABLE tailscale_serves (
    app        TEXT PRIMARY KEY,
    port       INTEGER NOT NULL UNIQUE,
    funnel     INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
