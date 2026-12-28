-- Adds storage for compose service overrides.
CREATE TABLE compose_service_overrides (
    app_id       TEXT    NOT NULL,
    service      TEXT    NOT NULL,
    memory_bytes INTEGER NOT NULL DEFAULT 0,
    nano_cpus    INTEGER NOT NULL DEFAULT 0,
    replicas     INTEGER NOT NULL DEFAULT 0,
    updated_at   TEXT    NOT NULL,
    PRIMARY KEY (app_id, service)
);
