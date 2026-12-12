-- Receiving side of "back up to another instance". Only hashes are stored.
CREATE TABLE peer_pairing_codes (
    code_hash  TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE peer_backup_clients (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    secret_hash TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

-- Marks a target that is another instance, so only encrypted objects are sent to it.
ALTER TABLE backup_targets ADD COLUMN peer INTEGER NOT NULL DEFAULT 0;
