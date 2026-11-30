-- Per-app CVE exceptions with a mandatory owner, reason and expiry. An expired row
-- stays for the record but never applies to the gate.
CREATE TABLE IF NOT EXISTS supply_chain_exceptions (
    id          TEXT PRIMARY KEY,
    app_name    TEXT NOT NULL,
    vuln_id     TEXT NOT NULL,
    owner       TEXT NOT NULL,
    reason      TEXT NOT NULL,
    expires_at  TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    created_by  TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_supply_chain_exceptions_app_vuln ON supply_chain_exceptions (app_name, vuln_id);
