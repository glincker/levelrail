-- Optional second destination for off-box control plane backups, with the last copy outcome.
ALTER TABLE control_plane_dr_settings ADD COLUMN copy_target_id TEXT NOT NULL DEFAULT '';
ALTER TABLE control_plane_dr_settings ADD COLUMN last_copy_at TEXT NOT NULL DEFAULT '';
ALTER TABLE control_plane_dr_settings ADD COLUMN last_copy_key TEXT NOT NULL DEFAULT '';
ALTER TABLE control_plane_dr_settings ADD COLUMN last_copy_error TEXT NOT NULL DEFAULT '';
