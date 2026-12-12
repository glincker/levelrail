-- Over-cap agent actions can be held for approval: the agent's choice, and the request each hold releases.
ALTER TABLE agents ADD COLUMN on_exceed TEXT NOT NULL DEFAULT 'refuse';
ALTER TABLE deploy_approvals ADD COLUMN held_agent_id TEXT NOT NULL DEFAULT '';
ALTER TABLE deploy_approvals ADD COLUMN held_method TEXT NOT NULL DEFAULT '';
ALTER TABLE deploy_approvals ADD COLUMN held_path TEXT NOT NULL DEFAULT '';
ALTER TABLE deploy_approvals ADD COLUMN held_used_at TEXT NOT NULL DEFAULT '';
