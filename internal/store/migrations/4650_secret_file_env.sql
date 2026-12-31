-- Secret variables delivered as files in tmpfs instead of environment entries.
ALTER TABLE desired_services ADD COLUMN secret_file_env TEXT NOT NULL DEFAULT '[]';
