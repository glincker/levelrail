-- What was last observed about a copy, beside its state.
ALTER TABLE database_copies ADD COLUMN lag_seconds INTEGER;
ALTER TABLE database_copies ADD COLUMN message TEXT NOT NULL DEFAULT '';
-- Set while only read copies need the port, so the last removal can release it.
ALTER TABLE database_mesh_ports ADD COLUMN for_copies INTEGER NOT NULL DEFAULT 0;
