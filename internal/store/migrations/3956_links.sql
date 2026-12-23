-- Links to other control planes. Link key state is encrypted in service_secret_values, never here.
CREATE TABLE links (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    role               TEXT NOT NULL CHECK (role IN ('listen', 'dial')),
    address            TEXT NOT NULL DEFAULT '',
    state              TEXT NOT NULL CHECK (state IN ('pending', 'active', 'suspended', 'revoked')),
    state_reason       TEXT NOT NULL DEFAULT '',
    peer_name          TEXT NOT NULL DEFAULT '',
    peer_key_hash      TEXT NOT NULL DEFAULT '',
    blob_version       INTEGER NOT NULL DEFAULT 0,
    pair_expires_at    INTEGER NOT NULL DEFAULT 0,
    local_confirmed_at INTEGER NOT NULL DEFAULT 0,
    peer_confirmed_at  INTEGER NOT NULL DEFAULT 0,
    window_start       INTEGER NOT NULL DEFAULT 0,
    window_count       INTEGER NOT NULL DEFAULT 0,
    created_by         TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    last_seen_at       INTEGER NOT NULL DEFAULT 0
);

-- Every link has its own peer key, so a key seen before (even on a revoked link) is refused.
CREATE UNIQUE INDEX idx_links_peer_key_hash ON links (peer_key_hash) WHERE peer_key_hash != '';

-- What the peer may do here. target is a project id or an app name; incarnation pins an app to one life of its name.
CREATE TABLE link_grants (
    link_id     TEXT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    target      TEXT NOT NULL,
    incarnation TEXT NOT NULL DEFAULT '',
    mode        TEXT NOT NULL DEFAULT '',
    granted_by  TEXT NOT NULL DEFAULT '',
    granted_at  INTEGER NOT NULL,
    PRIMARY KEY (link_id, kind, target)
);

-- Accepted request ids, kept until they expire so a repeat is refused.
CREATE TABLE link_requests (
    link_id    TEXT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL,
    kind       TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY (link_id, request_id)
);
