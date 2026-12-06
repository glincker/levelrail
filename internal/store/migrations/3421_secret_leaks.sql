-- A secret seen in an app's logs: the app, the secret name or key shape, times and a count. Never a value.
CREATE TABLE secret_leaks (
    id           TEXT PRIMARY KEY,
    app_name     TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    name         TEXT NOT NULL,
    first_seen   INTEGER NOT NULL,
    last_seen    INTEGER NOT NULL,
    hit_count    INTEGER NOT NULL,
    notified_at  INTEGER NOT NULL DEFAULT 0,
    dismissed_at INTEGER NOT NULL DEFAULT 0,
    UNIQUE (app_name, kind, name)
);
