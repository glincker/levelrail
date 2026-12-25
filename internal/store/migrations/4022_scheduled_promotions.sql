-- A scheduled deploy can also be a promotion: service_name stays the target
-- app, image is pinned when it is scheduled, promote_env is the plain env diff.
ALTER TABLE scheduled_deploys ADD COLUMN source_app TEXT NOT NULL DEFAULT '';
ALTER TABLE scheduled_deploys ADD COLUMN environment_id TEXT NOT NULL DEFAULT '';
ALTER TABLE scheduled_deploys ADD COLUMN release_id TEXT NOT NULL DEFAULT '';
ALTER TABLE scheduled_deploys ADD COLUMN include_env INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scheduled_deploys ADD COLUMN promote_env TEXT NOT NULL DEFAULT '';
ALTER TABLE scheduled_deploys ADD COLUMN batch_id TEXT NOT NULL DEFAULT '';
