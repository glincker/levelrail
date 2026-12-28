-- Adds storage for undoable server login changes.
CREATE TABLE node_account_seen (
    node_id    TEXT NOT NULL,
    subject    TEXT NOT NULL,
    first_seen TEXT NOT NULL,
    PRIMARY KEY (node_id, subject)
);

CREATE TABLE node_account_undos (
    id       TEXT PRIMARY KEY,
    node_id  TEXT NOT NULL,
    username TEXT NOT NULL,
    kind     TEXT NOT NULL,
    removed  TEXT NOT NULL DEFAULT '',
    deadline TEXT NOT NULL
);
