-- Per database opt-in for asking questions about its data.
CREATE TABLE database_ask (
	database_name TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	updated_by TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT ''
);

-- A later database reusing the name must not inherit the setting.
CREATE TRIGGER trg_desired_databases_drop_ask
AFTER DELETE ON desired_databases
BEGIN
	DELETE FROM database_ask WHERE database_name = OLD.name;
END;
