-- A static site has no container: its version on trial is a directory of files, served from this row alone.
ALTER TABLE deploy_candidates ADD COLUMN static_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE deploy_candidates ADD COLUMN static_digest TEXT NOT NULL DEFAULT '';
