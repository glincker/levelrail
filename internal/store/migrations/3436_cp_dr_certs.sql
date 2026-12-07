-- Runtime switch: leave the certificate store and ACME account out of off-box control plane backups.
ALTER TABLE control_plane_dr_settings ADD COLUMN exclude_certs INTEGER NOT NULL DEFAULT 0;
