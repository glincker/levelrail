-- Network shares attached to an app. Kept apart from service volumes so a
-- redeploy keeps them and volume backup or move never copies NAS data.
CREATE TABLE app_share_mounts (
    service_name    TEXT NOT NULL,
    name            TEXT NOT NULL,
    share_id        TEXT NOT NULL,
    container_path  TEXT NOT NULL,
    subpath         TEXT NOT NULL DEFAULT '',
    read_only       INTEGER NOT NULL DEFAULT 0,
    last_status     TEXT NOT NULL DEFAULT 'pending',
    last_error      TEXT NOT NULL DEFAULT '',
    last_checked_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (service_name, name)
);

CREATE INDEX idx_app_share_mounts_share ON app_share_mounts (share_id);

-- Bumped on every share edit so apps get a fresh Docker volume, not a stale one.
ALTER TABLE network_shares ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
