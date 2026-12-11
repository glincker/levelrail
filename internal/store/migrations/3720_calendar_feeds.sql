-- One private iCalendar feed link per user. Only the SHA-256 of the token is stored.
CREATE TABLE calendar_feeds (
    user_id    TEXT PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    -- Set when an API token created the link, so revoking that token also ends the feed.
    token_id   TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
