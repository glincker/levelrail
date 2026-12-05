-- Rules that send alerts to extra notification channels by app, project, team, severity and kind.
CREATE TABLE IF NOT EXISTS alert_routes (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL,
    position       INTEGER NOT NULL DEFAULT 100,
    enabled        INTEGER NOT NULL DEFAULT 1,
    is_default     INTEGER NOT NULL DEFAULT 0,
    continue_match INTEGER NOT NULL DEFAULT 0,
    app            TEXT NOT NULL DEFAULT '',
    project_id     TEXT NOT NULL DEFAULT '',
    team_id        TEXT NOT NULL DEFAULT '',
    severity       TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL DEFAULT '',
    channel_id     TEXT NOT NULL,
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
