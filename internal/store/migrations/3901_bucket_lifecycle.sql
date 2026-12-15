-- Per-bucket lifecycle rules: expire objects under a key prefix after N days, with the last run kept per rule.
CREATE TABLE bucket_lifecycle_rules (
    bucket_id         TEXT NOT NULL,
    id                TEXT NOT NULL,
    position          INTEGER NOT NULL,
    prefix            TEXT NOT NULL DEFAULT '',
    expire_after_days INTEGER NOT NULL,
    enabled           INTEGER NOT NULL DEFAULT 1,
    last_deleted      INTEGER NOT NULL DEFAULT 0,
    last_error        TEXT NOT NULL DEFAULT '',
    last_ran_at       TEXT,
    PRIMARY KEY (bucket_id, id)
);
