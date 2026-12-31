-- The time machine keeps one row for each distinct state of the server.
CREATE TABLE server_snapshots (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	at TEXT NOT NULL,
	hash TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	causes TEXT NOT NULL DEFAULT '[]',
	counts TEXT NOT NULL DEFAULT '{}',
	changes TEXT NOT NULL DEFAULT '{}',
	warnings TEXT NOT NULL DEFAULT '[]',
	unreadable TEXT NOT NULL DEFAULT '[]',
	doc BLOB NOT NULL
);
CREATE INDEX server_snapshots_at ON server_snapshots (at);
