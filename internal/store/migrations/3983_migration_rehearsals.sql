-- One run of an app's migration command against a temporary copy of a database.
-- output is masked before it is stored; schema_diff is JSON and only set for PostgreSQL.
CREATE TABLE migration_rehearsals (
    id             TEXT PRIMARY KEY,
    app_name       TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    database_name  TEXT NOT NULL,
    branch_name    TEXT NOT NULL,
    copy_mode      TEXT NOT NULL,
    image          TEXT NOT NULL,
    command        TEXT NOT NULL,
    command_source TEXT NOT NULL,
    status         TEXT NOT NULL,
    reason         TEXT NOT NULL DEFAULT '',
    exit_code      INTEGER,
    duration_ms    INTEGER NOT NULL DEFAULT 0,
    output         TEXT NOT NULL DEFAULT '',
    schema_diff    TEXT NOT NULL DEFAULT '',
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    finished_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_migration_rehearsals_app ON migration_rehearsals (app_name, created_at);
