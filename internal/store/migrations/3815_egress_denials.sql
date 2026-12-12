-- Denied outbound connections per app, collected from the egress sidecar's drop counters.
-- Rows are swept by age and by a row cap, both runtime settings.
CREATE TABLE egress_denials (
    app        TEXT NOT NULL,
    dst        TEXT NOT NULL,
    port       INTEGER NOT NULL,
    proto      TEXT NOT NULL,
    count      INTEGER NOT NULL,
    first_seen TEXT NOT NULL,
    last_seen  TEXT NOT NULL,
    PRIMARY KEY (app, dst, port, proto)
);
CREATE INDEX egress_denials_last_seen ON egress_denials(last_seen);
