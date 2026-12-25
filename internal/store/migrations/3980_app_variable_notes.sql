-- What a variable is for and where to get it. A note is readable by anyone who can read the app, so it never holds a value.
CREATE TABLE app_variable_notes (
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    note       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (app_name, key)
);
