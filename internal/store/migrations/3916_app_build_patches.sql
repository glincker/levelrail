-- Per-app Dockerfile override and ordered source patches applied to a git
-- checkout before the build. patches is a JSON array of {name, diff}.
ALTER TABLE app_build_settings ADD COLUMN dockerfile_override TEXT NOT NULL DEFAULT '';
ALTER TABLE app_build_settings ADD COLUMN patches TEXT NOT NULL DEFAULT '[]';
