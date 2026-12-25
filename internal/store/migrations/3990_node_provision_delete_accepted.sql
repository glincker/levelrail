-- When the provider accepted the delete of a server it had identified. NULL until then, and on
-- rows written before this column.
ALTER TABLE node_provisions ADD COLUMN delete_accepted_at TEXT;
