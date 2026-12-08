-- Per-database restore drill cadence. No row inherits the global interval; every_hours 0 turns drills off for that database.
CREATE TABLE database_drill_schedules (
	database_name TEXT PRIMARY KEY,
	every_hours   INTEGER NOT NULL,
	updated_at    TEXT NOT NULL
);
