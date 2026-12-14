-- One verification result per restore run: checksum state, a cheap table and row probe, duration, verdict.
CREATE TABLE restore_verifications (
    restore_history_id TEXT PRIMARY KEY REFERENCES restore_history(id) ON DELETE CASCADE,
    verdict TEXT NOT NULL CHECK (verdict IN ('pass', 'fail')),
    reason TEXT NOT NULL DEFAULT '',
    checksum_state TEXT NOT NULL CHECK (checksum_state IN ('matched', 'mismatch', 'unchecked')),
    table_count INTEGER NOT NULL DEFAULT -1,
    row_estimate INTEGER NOT NULL DEFAULT -1,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);
