-- Off by default. Keeps only the latest pushed author per opted-in app.
CREATE TABLE IF NOT EXISTS committer_notify (
    app_name         TEXT PRIMARY KEY,
    enabled          INTEGER NOT NULL DEFAULT 0,
    commit_sha       TEXT NOT NULL DEFAULT '',
    author_email     TEXT NOT NULL DEFAULT '',
    notified_attempt TEXT NOT NULL DEFAULT ''
);
