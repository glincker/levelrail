-- Automatic resource advisor state per app: opt out, cooldown, backoff and the change under verification.
CREATE TABLE advisor_auto_apply (
    app_name      TEXT PRIMARY KEY,
    opt_out       INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT '',
    dimension     TEXT NOT NULL DEFAULT '',
    before_value  INTEGER NOT NULL DEFAULT 0,
    after_value   INTEGER NOT NULL DEFAULT 0,
    applied_at    TEXT NOT NULL DEFAULT '',
    verify_until  TEXT NOT NULL DEFAULT '',
    backoff_until TEXT NOT NULL DEFAULT '',
    failures      INTEGER NOT NULL DEFAULT 0,
    message       TEXT NOT NULL DEFAULT '',
    attempts      INTEGER NOT NULL DEFAULT 0
);
