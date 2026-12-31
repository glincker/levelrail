-- A user's own marker on an app's charts, e.g. "sale started". at_ms is the time it marks.
CREATE TABLE app_chart_notes (
    id         TEXT PRIMARY KEY,
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    at_ms      INTEGER NOT NULL,
    text       TEXT NOT NULL,
    author     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX idx_app_chart_notes_app ON app_chart_notes (app_name, at_ms);
