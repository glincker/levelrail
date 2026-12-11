-- Shipped WAL is keyed per database instance, so a reused name never reads an
-- earlier database's WAL. Existing rows stay empty and keep <name>/wal/.
ALTER TABLE desired_databases ADD COLUMN wal_root TEXT NOT NULL DEFAULT '';
