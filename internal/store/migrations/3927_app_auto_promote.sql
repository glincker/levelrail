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
-- One row per release taken, so none is promoted twice. state: claimed, retry or done.
CREATE TABLE app_auto_promote_releases (
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    release_id TEXT NOT NULL,
    claimed_at TEXT NOT NULL,
    state      TEXT NOT NULL DEFAULT 'claimed',
    attempts   INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (app_name, release_id)
);
-- Who put a release into an app by way of auto-promotion, carried up the ladder.
CREATE TABLE app_auto_promote_release_people (
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    release_id TEXT NOT NULL,
    user_id    TEXT NOT NULL,
    PRIMARY KEY (app_name, release_id, user_id)
);
-- People besides the requester who may not decide an approval.
CREATE TABLE deploy_approval_co_requesters (
    approval_id TEXT NOT NULL,
    user_id     TEXT NOT NULL,
    PRIMARY KEY (approval_id, user_id)
);
