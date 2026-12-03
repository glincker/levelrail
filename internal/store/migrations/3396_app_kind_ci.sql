-- 'ci' marks a build only repository: pipelines run for it, nothing is ever deployed.
ALTER TABLE desired_services ADD COLUMN kind TEXT NOT NULL DEFAULT 'service';
