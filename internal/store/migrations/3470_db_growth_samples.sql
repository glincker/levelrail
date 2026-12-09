-- Size of each table and index per sample pass; index_name is empty for the table row itself.
CREATE TABLE IF NOT EXISTS db_growth_samples (
    database_name TEXT NOT NULL REFERENCES desired_databases(name) ON DELETE CASCADE,
    sampled_at    TEXT NOT NULL,
    schema_name   TEXT NOT NULL,
    table_name    TEXT NOT NULL,
    index_name    TEXT NOT NULL DEFAULT '',
    size_bytes    INTEGER NOT NULL,
    PRIMARY KEY (database_name, sampled_at, schema_name, table_name, index_name)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS db_growth_samples_at ON db_growth_samples (sampled_at);
