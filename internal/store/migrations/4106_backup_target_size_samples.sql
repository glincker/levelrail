-- One row per target and day, so growth can be forecast after retention prunes history.
CREATE TABLE IF NOT EXISTS backup_target_size_samples (
    target_id TEXT NOT NULL REFERENCES backup_targets(id) ON DELETE CASCADE,
    day       TEXT NOT NULL,
    bytes     INTEGER NOT NULL,
    objects   INTEGER NOT NULL,
    PRIMARY KEY (target_id, day)
);
