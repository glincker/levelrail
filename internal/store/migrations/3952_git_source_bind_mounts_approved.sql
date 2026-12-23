-- Set only when a root caller saved the services map with host bind mounts, so a push may deploy them. Any other edit clears it.
ALTER TABLE service_git_sources ADD COLUMN bind_mounts_approved INTEGER NOT NULL DEFAULT 0;
