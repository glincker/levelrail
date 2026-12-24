-- Root approval for a safe fix to apply without a click, and how its last run ended.
CREATE TABLE fixit_standing (
    fix_id     TEXT PRIMARY KEY,
    enabled    INTEGER NOT NULL DEFAULT 0,
    status     TEXT NOT NULL DEFAULT '',
    message    TEXT NOT NULL DEFAULT '',
    applied_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);
