-- Key for the calendar event ids, made once so they stay the same across restarts.
CREATE TABLE tls_calendar_uid_key (
    id  INTEGER PRIMARY KEY CHECK (id = 1),
    key TEXT NOT NULL
);
