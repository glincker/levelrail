-- Browser source maps per app and release, stored without source contents.
CREATE TABLE source_maps (
    resource_id TEXT    NOT NULL,
    release     TEXT    NOT NULL,
    file        TEXT    NOT NULL,
    size_bytes  INTEGER NOT NULL,
    uploaded_ns INTEGER NOT NULL,
    map         BLOB    NOT NULL,
    PRIMARY KEY (resource_id, release, file)
);
