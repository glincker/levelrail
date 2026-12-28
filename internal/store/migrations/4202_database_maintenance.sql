-- Maintenance runs started from the database advisor.
CREATE TABLE database_maintenance (
    id            TEXT PRIMARY KEY,
    database_name TEXT NOT NULL,
    schema_name   TEXT NOT NULL,
    table_name    TEXT NOT NULL,
    action        TEXT NOT NULL,
    state         TEXT NOT NULL,
    error         TEXT NOT NULL DEFAULT '',
    requested_by  TEXT NOT NULL DEFAULT '',
    started_at    TEXT NOT NULL,
    finished_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX database_maintenance_by_db ON database_maintenance (database_name, started_at);
-- One running action per table, held by the database so two requests cannot both start.
CREATE UNIQUE INDEX database_maintenance_running ON database_maintenance (database_name, schema_name, table_name) WHERE state = 'running';
