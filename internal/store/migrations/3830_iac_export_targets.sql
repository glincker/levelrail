-- Where each app was last exported to git, and what the last drift check found.
CREATE TABLE iac_export_targets (
    app        TEXT NOT NULL PRIMARY KEY,
    repo       TEXT NOT NULL,
    path       TEXT NOT NULL,
    base       TEXT NOT NULL DEFAULT '',
    state      TEXT NOT NULL DEFAULT '',
    head_sha   TEXT NOT NULL DEFAULT '',
    checked_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);
