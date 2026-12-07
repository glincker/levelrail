-- Per environment default resources for apps created without their own.
CREATE TABLE IF NOT EXISTS environment_defaults (
    environment_id       TEXT PRIMARY KEY REFERENCES environments(id) ON DELETE CASCADE,
    memory_bytes         INTEGER NOT NULL DEFAULT 0,
    nano_cpus            INTEGER NOT NULL DEFAULT 0,
    request_memory_bytes INTEGER NOT NULL DEFAULT 0,
    request_nano_cpus    INTEGER NOT NULL DEFAULT 0,
    updated_at           TEXT NOT NULL
);
