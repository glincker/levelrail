-- Fingerprint of the master key the last escrow bundle holds, so a rotation
-- can flag the bundle as stale. Empty for bundles made before this column.
ALTER TABLE control_plane_dr_settings ADD COLUMN escrow_master_fp TEXT NOT NULL DEFAULT '';

-- Set when a master key had to be generated while encrypted secrets already
-- existed, so status and doctor keep warning while that key is active.
CREATE TABLE IF NOT EXISTS master_key_missing (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    master_fp   TEXT NOT NULL,
    detected_at TEXT NOT NULL
);
