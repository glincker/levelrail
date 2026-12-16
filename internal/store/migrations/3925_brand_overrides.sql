-- Operator edits to the file brand. An empty column inherits the brand file.
CREATE TABLE brand_overrides (
    id                 INTEGER PRIMARY KEY CHECK (id = 1),
    name               TEXT NOT NULL DEFAULT '',
    primary_color      TEXT NOT NULL DEFAULT '',
    primary_color_dark TEXT NOT NULL DEFAULT '',
    logo_svg           TEXT NOT NULL DEFAULT '',
    support_url        TEXT NOT NULL DEFAULT '',
    support_email      TEXT NOT NULL DEFAULT '',
    docs_url           TEXT NOT NULL DEFAULT '',
    discussions_url    TEXT NOT NULL DEFAULT ''
);

INSERT INTO brand_overrides (id) VALUES (1);
