-- Per app "auto-promote after soak" switch, who enabled it and the last automatic result.
CREATE TABLE app_auto_promote (
    app_name         TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    enabled          INTEGER NOT NULL DEFAULT 0,
    target_app       TEXT NOT NULL DEFAULT '',
    enabled_by_type  TEXT NOT NULL DEFAULT '',
    enabled_by_id    TEXT NOT NULL DEFAULT '',
    enabled_by_name  TEXT NOT NULL DEFAULT '',
    last_result      TEXT NOT NULL DEFAULT '',
    last_detail      TEXT NOT NULL DEFAULT '',
    last_target      TEXT NOT NULL DEFAULT '',
    last_release     TEXT NOT NULL DEFAULT '',
    last_approval_id TEXT NOT NULL DEFAULT '',
    last_at          TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL DEFAULT ''
);
-- One row per release already handled, so no release is promoted twice.
CREATE TABLE app_auto_promote_releases (
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    release_id TEXT NOT NULL,
    claimed_at TEXT NOT NULL,
    PRIMARY KEY (app_name, release_id)
);
