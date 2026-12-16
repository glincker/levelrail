-- Preview trigger filters (target branches, head include and exclude globs, any-of labels) as one JSON object; empty keeps the older behavior.
ALTER TABLE preview_app_settings ADD COLUMN trigger_filters TEXT NOT NULL DEFAULT '';
