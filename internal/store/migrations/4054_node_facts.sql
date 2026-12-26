-- The last facts each server reported, kept so the inventory survives a restart or an offline node.
CREATE TABLE node_facts (
	node_id    TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
	facts      TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
