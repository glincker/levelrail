-- Proxy configuration repositories (check only) and the evidence per commit.
CREATE TABLE IF NOT EXISTS proxy_repos (
    id               TEXT PRIMARY KEY,
    name             TEXT NOT NULL UNIQUE,
    repo_url         TEXT NOT NULL,
    branch           TEXT NOT NULL,
    path             TEXT NOT NULL DEFAULT '',
    engine           TEXT NOT NULL,
    target           TEXT NOT NULL DEFAULT '',
    connection_id    TEXT NOT NULL DEFAULT '',
    mode             TEXT NOT NULL DEFAULT 'check',
    enabled          INTEGER NOT NULL DEFAULT 1,
    created_by       TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    last_checked_at  TEXT NOT NULL DEFAULT '',
    last_error       TEXT NOT NULL DEFAULT '',
    last_commit      TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS proxy_releases (
    id          TEXT PRIMARY KEY,
    repo_id     TEXT NOT NULL REFERENCES proxy_repos(id) ON DELETE CASCADE,
    commit_sha  TEXT NOT NULL,
    author      TEXT NOT NULL DEFAULT '',
    triggered   TEXT NOT NULL,
    state       TEXT NOT NULL,
    verdict     TEXT NOT NULL,
    file_hash   TEXT NOT NULL DEFAULT '',
    image       TEXT NOT NULL DEFAULT '',
    findings    TEXT NOT NULL DEFAULT '[]',
    output      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS proxy_releases_repo ON proxy_releases(repo_id, created_at);

CREATE TABLE IF NOT EXISTS proxy_repo_deliveries (
    repo_id     TEXT NOT NULL REFERENCES proxy_repos(id) ON DELETE CASCADE,
    delivery_id TEXT NOT NULL,
    received_at TEXT NOT NULL,
    PRIMARY KEY (repo_id, delivery_id)
);
