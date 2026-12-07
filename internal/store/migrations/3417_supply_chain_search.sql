-- Lookup index of the packages and findings of stored SBOMs, for fleet search.
-- It is derived data: rows are rebuilt from SBOM documents when missing.
CREATE TABLE IF NOT EXISTS supply_chain_index (
    attempt_id TEXT PRIMARY KEY,
    app_name   TEXT NOT NULL,
    packages   INTEGER NOT NULL DEFAULT 0,
    findings   INTEGER NOT NULL DEFAULT 0,
    packages_truncated  INTEGER NOT NULL DEFAULT 0,
    findings_truncated  INTEGER NOT NULL DEFAULT 0,
    -- scanned_at of the scan the findings rows came from.
    findings_scanned_at TEXT NOT NULL DEFAULT '',
    -- Failed attempts to index the SBOM; the cap stops retries.
    failures   INTEGER NOT NULL DEFAULT 0,
    indexed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_supply_chain_index_app ON supply_chain_index (app_name, indexed_at DESC);

CREATE TABLE IF NOT EXISTS supply_chain_packages (
    attempt_id TEXT NOT NULL,
    name_key   TEXT NOT NULL,
    name       TEXT NOT NULL,
    version    TEXT NOT NULL DEFAULT '',
    type       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_supply_chain_packages_lookup ON supply_chain_packages (attempt_id, name_key);

CREATE TABLE IF NOT EXISTS supply_chain_findings (
    attempt_id    TEXT NOT NULL,
    vuln_key      TEXT NOT NULL,
    vuln_id       TEXT NOT NULL,
    package_key   TEXT NOT NULL DEFAULT '',
    package       TEXT NOT NULL DEFAULT '',
    version       TEXT NOT NULL DEFAULT '',
    fixed_version TEXT NOT NULL DEFAULT '',
    severity      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_supply_chain_findings_vuln ON supply_chain_findings (attempt_id, vuln_key);
CREATE INDEX IF NOT EXISTS idx_supply_chain_findings_package ON supply_chain_findings (attempt_id, package_key);
