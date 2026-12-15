-- Per-project scan gate that apps inherit unless they have their own, and the signed attestation of each build.
CREATE TABLE project_supply_chain_policy (
    project_id TEXT NOT NULL PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    scan_gate  TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE build_attestations (
    attempt_id   TEXT NOT NULL PRIMARY KEY,
    app_name     TEXT NOT NULL,
    image_digest TEXT NOT NULL,
    key_id       TEXT NOT NULL,
    envelope     TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX idx_build_attestations_app ON build_attestations (app_name);
