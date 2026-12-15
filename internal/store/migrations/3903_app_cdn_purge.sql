-- Per-app setting for purging the CDN edge cache after a deploy; no row means on.
CREATE TABLE app_cdn_purge_settings (
    app_name        TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    purge_on_deploy INTEGER NOT NULL DEFAULT 1,
    updated_at      TEXT NOT NULL,
    updated_by      TEXT NOT NULL DEFAULT ''
);
