-- Copies of one database across zones: one writer, async replicas.
CREATE TABLE database_copies (
    database_name TEXT NOT NULL,
    node_id TEXT NOT NULL,
    zone TEXT NOT NULL CHECK (zone <> ''),
    role TEXT NOT NULL CHECK (role IN ('primary', 'replica')),
    state TEXT NOT NULL DEFAULT 'pending',
    lag_bytes INTEGER,
    fence_epoch INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (database_name, node_id)
);
CREATE UNIQUE INDEX database_copies_zone ON database_copies (database_name, zone);
CREATE UNIQUE INDEX database_copies_writer ON database_copies (database_name) WHERE role = 'primary';

-- Set while a fence record exists, so a database without one never depends on reading it.
ALTER TABLE desired_databases ADD COLUMN has_writer_fence INTEGER NOT NULL DEFAULT 0;

-- The current writer epoch. A container from an older epoch is never started.
CREATE TABLE database_fences (
    database_name TEXT PRIMARY KEY,
    incarnation TEXT NOT NULL,
    epoch INTEGER NOT NULL CHECK (epoch >= 1),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
