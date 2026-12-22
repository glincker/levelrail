-- SNMPv3 monitoring settings per NAS host. Passwords live in internal/secrets, never here. Zero means the server default.
CREATE TABLE nas_snmp_hosts (
    host TEXT PRIMARY KEY,
    port INTEGER NOT NULL DEFAULT 161,
    username TEXT NOT NULL,
    auth_protocol TEXT NOT NULL,
    priv_protocol TEXT NOT NULL,
    timeout_seconds INTEGER NOT NULL DEFAULT 0,
    retries INTEGER NOT NULL DEFAULT 0,
    disk_temp_warn_c INTEGER NOT NULL DEFAULT 0,
    disk_temp_crit_c INTEGER NOT NULL DEFAULT 0,
    volume_warn_percent INTEGER NOT NULL DEFAULT 0,
    volume_crit_percent INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
