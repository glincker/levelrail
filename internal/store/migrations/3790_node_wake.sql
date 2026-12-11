-- Wake on LAN settings and the last wake of a node. Holds a network address, never a secret.
CREATE TABLE node_wake (
	node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
	mac TEXT NOT NULL,
	broadcast TEXT NOT NULL DEFAULT '',
	last_wake_at TEXT NOT NULL DEFAULT '',
	came_up_at TEXT NOT NULL DEFAULT ''
);
