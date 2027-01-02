-- Connected sandbox provider accounts; the API key stays in the secrets manager.
CREATE TABLE sandbox_accounts (
    id         TEXT PRIMARY KEY,
    provider   TEXT NOT NULL,
    name       TEXT NOT NULL UNIQUE,
    login      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
