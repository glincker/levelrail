-- A canary built from the app's git source keeps what it was built from, and the release it was started
-- beside, so promoting it never puts an older commit over a newer deploy.
ALTER TABLE canary_releases ADD COLUMN git_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE canary_releases ADD COLUMN commit_sha TEXT NOT NULL DEFAULT '';
ALTER TABLE canary_releases ADD COLUMN base_image TEXT NOT NULL DEFAULT '';
