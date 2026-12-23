-- How each domain is reached: the operator's override and the last detection.
CREATE TABLE domain_reach (
    domain        TEXT PRIMARY KEY,
    override_mode TEXT NOT NULL DEFAULT '',
    detected_mode TEXT NOT NULL DEFAULT '',
    reason        TEXT NOT NULL DEFAULT '',
    detected_at   TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL DEFAULT ''
);

-- Per-host DNS-01 requests become overrides; the old table stays unused for one release.
INSERT INTO domain_reach (domain, override_mode, updated_at)
SELECT domain, 'dns01', requested_at FROM domain_acme_challenge WHERE challenge = 'dns01';
