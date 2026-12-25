-- Copies of outside images, and the last registry answer for each running digest.
CREATE TABLE kept_images (
    id TEXT PRIMARY KEY,
    source_repo TEXT NOT NULL,
    source_digest TEXT NOT NULL,
    copy_ref TEXT NOT NULL,
    copy_digest TEXT NOT NULL,
    credential_id TEXT NOT NULL DEFAULT '',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    config_digest TEXT NOT NULL DEFAULT '',
    platform TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    UNIQUE (source_repo, source_digest)
);

CREATE TABLE image_upstream (
    source_repo TEXT NOT NULL,
    source_digest TEXT NOT NULL,
    credential_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    read_ok INTEGER NOT NULL DEFAULT 0,
    read_login INTEGER NOT NULL DEFAULT 0,
    checked_at INTEGER NOT NULL DEFAULT 0,
    asked_at INTEGER NOT NULL,
    asked_state TEXT NOT NULL,
    PRIMARY KEY (source_repo, source_digest, credential_id)
);
