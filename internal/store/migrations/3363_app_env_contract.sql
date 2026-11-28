-- Required env keys declared once per app. epoch ties a rule to one app
-- instance (app_cache_epochs) so a recreated same-name app starts empty.
CREATE TABLE app_env_contract (
    app        TEXT NOT NULL,
    epoch      TEXT NOT NULL,
    key        TEXT NOT NULL,
    required   INTEGER NOT NULL DEFAULT 1,
    format     TEXT NOT NULL DEFAULT '',
    secret     INTEGER NOT NULL DEFAULT 0,
    source     TEXT NOT NULL DEFAULT 'manual',
    updated_at TEXT NOT NULL,
    PRIMARY KEY (app, epoch, key)
);
