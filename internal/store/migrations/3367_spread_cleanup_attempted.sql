-- attempted_at is the last failed cleanup try (retry wait); separate from 3366 because that file shipped without it.
ALTER TABLE spread_cleanup_nodes ADD COLUMN attempted_at TEXT NOT NULL DEFAULT '';
