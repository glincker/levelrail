-- Certificate signing requests for a company CA. The private key lives in the
-- secrets store under secret_ref, never in this table.
CREATE TABLE tls_library_requests (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    sans              TEXT NOT NULL DEFAULT '[]',
    key_algorithm     TEXT NOT NULL,
    csr_pem           TEXT NOT NULL,
    secret_ref        TEXT NOT NULL,
    status            TEXT NOT NULL DEFAULT 'pending',
    created_by        TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    completed_cert_id TEXT NOT NULL DEFAULT ''
);
