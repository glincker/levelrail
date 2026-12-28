-- Repository issues opened from an error group or a post-mortem action item.
CREATE TABLE issue_links (
    kind       TEXT NOT NULL,
    app_name   TEXT NOT NULL,
    ref        TEXT NOT NULL,
    number     INTEGER NOT NULL,
    url        TEXT NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    PRIMARY KEY (kind, app_name, ref)
);
