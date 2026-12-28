-- Adds storage for app archive sources.
CREATE TABLE app_archive_sources (
    app_name        TEXT PRIMARY KEY,
    kind            TEXT NOT NULL,
    url             TEXT NOT NULL,
    repo            TEXT NOT NULL,
    asset           TEXT NOT NULL,
    sha256          TEXT NOT NULL,
    build_type      TEXT NOT NULL,
    enabled_by_type TEXT NOT NULL,
    enabled_by_id   TEXT NOT NULL,
    last_version    TEXT NOT NULL,
    last_error      TEXT NOT NULL,
    checked_at      TEXT NOT NULL
);
