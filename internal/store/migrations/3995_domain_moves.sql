-- One row per "move to a new domain" job; record holds the plan shown and the state of each step.
CREATE TABLE IF NOT EXISTS domain_moves (
	id          TEXT PRIMARY KEY,
	from_domain TEXT NOT NULL,
	to_domain   TEXT NOT NULL,
	status      TEXT NOT NULL,
	record      TEXT NOT NULL,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_domain_moves_created ON domain_moves (created_at DESC);

-- What a move wrote in one app, sealed. Kept apart from record so it can be dropped on its own.
CREATE TABLE IF NOT EXISTS domain_move_values (
	move_id       TEXT NOT NULL,
	app           TEXT NOT NULL,
	before_sealed BLOB NOT NULL,
	after_sealed  BLOB NOT NULL,
	saved_at      TEXT NOT NULL,
	PRIMARY KEY (move_id, app)
);

-- A trigger catches every delete path, so a new app of the same name never gets these values.
CREATE TRIGGER IF NOT EXISTS desired_services_drop_domain_move_values AFTER DELETE ON desired_services
BEGIN
	DELETE FROM domain_move_values WHERE app = OLD.name;
END;
