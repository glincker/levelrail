-- One row per warning from open to clear. cleared_at is empty while the warning holds.
CREATE TABLE attention_episodes (
    id                   TEXT PRIMARY KEY,
    item_key             TEXT NOT NULL,
    kind                 TEXT NOT NULL,
    resource             TEXT NOT NULL DEFAULT '',
    severity             TEXT NOT NULL,
    title                TEXT NOT NULL DEFAULT '',
    detail               TEXT NOT NULL DEFAULT '',
    link                 TEXT NOT NULL DEFAULT '',
    app                  TEXT NOT NULL DEFAULT '',
    read_visible         INTEGER NOT NULL DEFAULT 0,
    silenced             INTEGER NOT NULL DEFAULT 0,
    silenced_by          TEXT NOT NULL DEFAULT '',
    opened_at            TEXT NOT NULL,
    missing_since        TEXT NOT NULL DEFAULT '',
    cleared_at           TEXT NOT NULL DEFAULT '',
    notified_at          TEXT NOT NULL DEFAULT '',
    resolved_notified_at TEXT NOT NULL DEFAULT '',
    attempts             INTEGER NOT NULL DEFAULT 0,
    next_attempt_at      TEXT NOT NULL DEFAULT '',
    send_error           TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX attention_episodes_open ON attention_episodes (item_key) WHERE cleared_at = '';
CREATE INDEX attention_episodes_opened ON attention_episodes (opened_at DESC);
