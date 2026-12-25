-- The server a run started on. Its snapshot is there, so a run stops when the database is on another one.
ALTER TABLE db_upgrade_runs ADD COLUMN node_id TEXT NOT NULL DEFAULT '';
UPDATE db_upgrade_runs SET node_id = COALESCE((SELECT d.node_id FROM desired_databases d WHERE d.name = db_upgrade_runs.database_name), '')
WHERE state NOT IN ('succeeded', 'reverted', 'failed');
