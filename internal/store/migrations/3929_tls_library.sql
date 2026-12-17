-- Own certificates library: shared certificates matched to hosts by SAN.
-- Certificate and key PEM live in the secrets store, never in these rows.
CREATE TABLE tls_library_cert (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    active_version INTEGER NOT NULL,
    status         TEXT NOT NULL DEFAULT 'active',
    created_at     TEXT NOT NULL,
    created_by     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE tls_library_version (
    cert_id     TEXT NOT NULL REFERENCES tls_library_cert(id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    sans_json   TEXT NOT NULL DEFAULT '[]',
    issuer      TEXT NOT NULL DEFAULT '',
    not_before  TEXT NOT NULL,
    not_after   TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    secret_ref  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    PRIMARY KEY (cert_id, version)
);
