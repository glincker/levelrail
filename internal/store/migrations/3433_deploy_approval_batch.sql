-- Groups the approvals one bulk environment promote raised, so one decision covers them all.
ALTER TABLE deploy_approvals ADD COLUMN batch_id TEXT NOT NULL DEFAULT '';
