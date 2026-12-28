-- Where a scheduled query's result is sent. fingerprint pins the SQL the delivery was approved for.
CREATE TABLE IF NOT EXISTS database_sql_reports (
    schedule_id  TEXT PRIMARY KEY REFERENCES database_sql_schedules(id) ON DELETE CASCADE,
    channel_id   TEXT NOT NULL,
    send_when    TEXT NOT NULL,
    format       TEXT NOT NULL,
    match_column TEXT NOT NULL DEFAULT '',
    match_op     TEXT NOT NULL DEFAULT '',
    match_value  TEXT NOT NULL DEFAULT '',
    fingerprint  TEXT NOT NULL,
    last_status  TEXT NOT NULL DEFAULT '',
    last_at      TEXT NOT NULL DEFAULT ''
);
