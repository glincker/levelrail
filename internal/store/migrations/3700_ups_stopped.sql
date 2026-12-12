-- What the ordered stop turned off on battery, so power return starts only that.
CREATE TABLE ups_stopped (
	kind       TEXT NOT NULL CHECK (kind IN ('app', 'database')),
	name       TEXT NOT NULL,
	stage      INTEGER NOT NULL,
	state      INTEGER NOT NULL DEFAULT 0, -- 0 stopping, 1 ours, 2 taken over by a user
	stopped_at TEXT NOT NULL,
	PRIMARY KEY (kind, name)
);

-- A user stop or start after ours takes the resource over.
CREATE TRIGGER ups_stopped_app_override AFTER UPDATE OF suspended ON desired_services
BEGIN
	UPDATE ups_stopped SET state = 2 WHERE kind = 'app' AND name = NEW.name AND state = 1;
END;

CREATE TRIGGER ups_stopped_database_override AFTER UPDATE OF suspended ON desired_databases
BEGIN
	UPDATE ups_stopped SET state = 2 WHERE kind = 'database' AND name = NEW.name AND state = 1;
END;

CREATE TRIGGER ups_stopped_app_delete AFTER DELETE ON desired_services
BEGIN
	DELETE FROM ups_stopped WHERE kind = 'app' AND name = OLD.name;
END;

CREATE TRIGGER ups_stopped_database_delete AFTER DELETE ON desired_databases
BEGIN
	DELETE FROM ups_stopped WHERE kind = 'database' AND name = OLD.name;
END;
