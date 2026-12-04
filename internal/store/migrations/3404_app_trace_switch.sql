-- What the "traces with one switch" feature wrote to an app, so turning it off removes only that.
CREATE TABLE IF NOT EXISTS app_trace_switch (
    app_name   TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    state      TEXT NOT NULL DEFAULT '{}',
    enabled_at TEXT NOT NULL DEFAULT ''
);
