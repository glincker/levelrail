-- Passwords and communities live in the secrets store, never here.
CREATE TABLE network_device_snmp (
    device_id     TEXT PRIMARY KEY,
    version       TEXT NOT NULL,
    port          INTEGER NOT NULL DEFAULT 0,
    username      TEXT NOT NULL DEFAULT '',
    auth_protocol TEXT NOT NULL DEFAULT '',
    priv_protocol TEXT NOT NULL DEFAULT ''
);
