-- An in-place point-in-time restore records what it did to the database as it goes, so a restart can settle it.
-- fork_state: '' not started on the new data, 'open' started and unresolved, 'kept' promoted, 'undone' rolled back.
-- held_volume is the data volume whose contents may be incomplete, safety_volume the copy from before the restore.
ALTER TABLE pitr_restore_history ADD COLUMN fork_state TEXT NOT NULL DEFAULT '';
ALTER TABLE pitr_restore_history ADD COLUMN forked_at TEXT NOT NULL DEFAULT '';
ALTER TABLE pitr_restore_history ADD COLUMN held_volume TEXT NOT NULL DEFAULT '';
ALTER TABLE pitr_restore_history ADD COLUMN safety_volume TEXT NOT NULL DEFAULT '';
