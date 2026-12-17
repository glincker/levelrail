-- Last served certificate check, one row, so it survives a restart.
CREATE TABLE tls_served_result (
    id     INTEGER PRIMARY KEY CHECK (id = 1),
    result TEXT NOT NULL
);
