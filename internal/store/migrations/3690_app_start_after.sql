-- What an app starts after: other apps or managed databases.
CREATE TABLE app_start_after (
    app    TEXT NOT NULL,
    kind   TEXT NOT NULL CHECK (kind IN ('app', 'database')),
    target TEXT NOT NULL,
    PRIMARY KEY (app, kind, target)
);

CREATE TRIGGER app_start_after_forget AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_start_after WHERE app = OLD.name;
END;
