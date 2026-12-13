-- A promotion now runs: it moves requested -> running -> done or failed. Only requested and running block another request.
ALTER TABLE database_promotions ADD COLUMN error TEXT NOT NULL DEFAULT '';
ALTER TABLE database_promotions ADD COLUMN started_at TEXT;
ALTER TABLE database_promotions ADD COLUMN finished_at TEXT;
DROP INDEX database_promotions_open;
CREATE UNIQUE INDEX database_promotions_open ON database_promotions (database_name) WHERE state IN ('requested', 'running');
