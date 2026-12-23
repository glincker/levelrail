-- Spent alert action link ids, kept until the link would have expired anyway so a restart cannot reopen a used link.
CREATE TABLE action_link_spent (
    link_id    TEXT PRIMARY KEY,
    expires_at TEXT NOT NULL
);
CREATE INDEX idx_action_link_spent_expires ON action_link_spent (expires_at);
