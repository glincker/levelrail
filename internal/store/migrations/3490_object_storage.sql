-- Built-in object storage: widen backup_targets.provider without a table rebuild,
-- because tables referencing it would cascade on DROP.
ALTER TABLE backup_targets ADD COLUMN provider_wide TEXT NOT NULL DEFAULT 'custom';
UPDATE backup_targets SET provider_wide = provider;
ALTER TABLE backup_targets DROP COLUMN provider; -- compat-break: re-added below under the same name without the CHECK list
ALTER TABLE backup_targets RENAME COLUMN provider_wide TO provider; -- compat-break: restores the original column name

CREATE TABLE object_storage_settings (
	id          INTEGER PRIMARY KEY CHECK (id = 1),
	enabled     INTEGER NOT NULL DEFAULT 0,
	public_host TEXT NOT NULL DEFAULT '',
	updated_at  TEXT NOT NULL DEFAULT ''
);

ALTER TABLE storage_buckets ADD COLUMN backend_bucket TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_buckets ADD COLUMN state TEXT NOT NULL DEFAULT 'ready' CHECK (state IN ('pending', 'ready', 'deleting', 'failed'));
ALTER TABLE storage_buckets ADD COLUMN state_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_buckets ADD COLUMN purge INTEGER NOT NULL DEFAULT 0;
