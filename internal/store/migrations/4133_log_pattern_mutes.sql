-- Adds storage for muted log error patterns.
CREATE TABLE log_pattern_mutes (
    app          TEXT NOT NULL,
    signature_id TEXT NOT NULL,
    muted_at     TEXT NOT NULL,
    PRIMARY KEY (app, signature_id)
);
