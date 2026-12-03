-- Hourly per name counters behind the egress dry run report, so counts and first seen
-- times outlive a restart. Times are unix nanoseconds.
CREATE TABLE egress_dryrun_names (
    app        TEXT NOT NULL,
    qname      TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    hour       INTEGER NOT NULL,
    count      INTEGER NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (app, qname, reason, hour)
);
CREATE INDEX egress_dryrun_names_last ON egress_dryrun_names(last_seen);
