-- Managed Redis logins, kept because the server forgets ACL users on restart. Hashes only.
CREATE TABLE IF NOT EXISTS database_redis_acl (
    database_name TEXT NOT NULL,
    role          TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    preset        TEXT NOT NULL,
    enabled       INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (database_name, role)
);
