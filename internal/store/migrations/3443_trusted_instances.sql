-- Other installations whose signed documents this one accepts, pinned once by a root user. used_release_records keeps the hash of every release record already accepted so one cannot be replayed.
CREATE TABLE trusted_instances (
	key_id      TEXT PRIMARY KEY,
	public_key  TEXT NOT NULL,
	label       TEXT NOT NULL DEFAULT '',
	added_by    TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL
);

CREATE TABLE used_release_records (
	record_hash  TEXT PRIMARY KEY,
	used_at      TEXT NOT NULL
);
