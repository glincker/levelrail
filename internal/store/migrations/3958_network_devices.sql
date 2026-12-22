-- Network gear the operator added. The last check result is kept so reads never touch the network.
CREATE TABLE network_devices (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    address         TEXT NOT NULL UNIQUE,
    kind            TEXT NOT NULL,
    admin_url       TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'unknown' CHECK (status IN ('unknown', 'online', 'offline')),
    last_checked_at TEXT NOT NULL DEFAULT '',
    last_online_at  TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
