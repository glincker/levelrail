-- Persisted mesh DNS lookups behind the egress dry run, so the report survives a restart.
-- Rows are swept by age and by a row cap, both runtime settings.
CREATE TABLE egress_dryrun_log (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    app       TEXT NOT NULL,
    qname     TEXT NOT NULL,
    reason    TEXT NOT NULL DEFAULT '',
    seen_at   TEXT NOT NULL
);
CREATE INDEX egress_dryrun_log_app_seen ON egress_dryrun_log(app, seen_at);
CREATE INDEX egress_dryrun_log_seen ON egress_dryrun_log(seen_at);
