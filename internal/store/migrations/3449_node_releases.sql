-- What a node release leaves behind, so a lost response or an expired record can be issued again to the same receiver. record is the signed public document, never key material.
CREATE TABLE node_releases (
	node_id      TEXT PRIMARY KEY,
	profile_id   TEXT NOT NULL,
	to_key_id    TEXT NOT NULL,
	provider     TEXT NOT NULL,
	machine_id   TEXT NOT NULL,
	key_removed  INTEGER NOT NULL DEFAULT 0,
	warning      TEXT NOT NULL DEFAULT '',
	record       TEXT NOT NULL DEFAULT '',
	release_id   TEXT NOT NULL DEFAULT '',
	first_issued_at TEXT NOT NULL DEFAULT '',
	updated_at   TEXT NOT NULL
);
