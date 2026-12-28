-- Named commands per app, run on demand in the app's container, with their run history.
CREATE TABLE IF NOT EXISTS app_commands (
    id          TEXT PRIMARY KEY,
    app         TEXT NOT NULL,
    name        TEXT NOT NULL,
    command     TEXT NOT NULL,
    confirm     INTEGER NOT NULL DEFAULT 1,
    run_ability TEXT NOT NULL DEFAULT 'root',
    updated_at  TEXT NOT NULL,
    UNIQUE (app, name)
);

CREATE TABLE IF NOT EXISTS app_command_runs (
    id          TEXT PRIMARY KEY,
    app         TEXT NOT NULL,
    name        TEXT NOT NULL,
    actor       TEXT NOT NULL DEFAULT '',
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL,
    exit_code   INTEGER NOT NULL,
    output      TEXT NOT NULL DEFAULT '',
    error       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS app_command_runs_by_command ON app_command_runs (app, name, started_at);

-- A later app of the same name must not inherit commands.
CREATE TRIGGER IF NOT EXISTS desired_services_drop_app_commands AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_commands WHERE app = OLD.name;
    DELETE FROM app_command_runs WHERE app = OLD.name;
END;
