-- Operator supplied root CA certificates trusted for outbound TLS. Public certificates, never keys.
CREATE TABLE tls_trust_anchors (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    pem         TEXT NOT NULL,
    fingerprint TEXT NOT NULL UNIQUE,
    subject     TEXT NOT NULL DEFAULT '',
    not_after   INTEGER NOT NULL,
    created_at  INTEGER NOT NULL,
    created_by  TEXT NOT NULL DEFAULT ''
);
