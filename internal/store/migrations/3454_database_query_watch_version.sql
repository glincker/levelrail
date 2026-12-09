-- A run result must only apply to the settings it measured, so each save of a watch bumps this counter.
ALTER TABLE database_query_watches ADD COLUMN settings_version INTEGER NOT NULL DEFAULT 1;
