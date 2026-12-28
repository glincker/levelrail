-- Captures of server configuration files. File contents are one encrypted secret per snapshot.
CREATE TABLE IF NOT EXISTS host_config_snapshots (
    id         TEXT PRIMARY KEY,
    sha256     TEXT NOT NULL,
    files      INTEGER NOT NULL,
    created_at TEXT NOT NULL
);
