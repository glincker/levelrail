-- Per-app baseline of critical findings for the release being served, and the
-- result of the last scheduled rescan. A redeploy replaces the row.
CREATE TABLE IF NOT EXISTS supply_chain_rescan (
    app_name     TEXT PRIMARY KEY,
    attempt_id   TEXT NOT NULL,
    baseline_ids TEXT NOT NULL DEFAULT '[]',
    current_ids  TEXT NOT NULL DEFAULT '[]',
    scanned_at   TEXT NOT NULL
);
