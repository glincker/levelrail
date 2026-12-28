-- Adds storage for compose stack moves.
CREATE TABLE compose_stack_moves (
    app_id     TEXT PRIMARY KEY,
    to_node_id TEXT NOT NULL,
    status     TEXT NOT NULL,
    phase      TEXT NOT NULL DEFAULT '',
    detail     TEXT NOT NULL DEFAULT '',
    members    TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
