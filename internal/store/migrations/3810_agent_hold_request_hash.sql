-- A held agent action is released only for the exact request (method, path, query, body) that was held,
-- and one agent cannot have two open holds for the same request.
ALTER TABLE deploy_approvals ADD COLUMN held_request_hash TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_deploy_approvals_open_agent_hold
	ON deploy_approvals (held_agent_id, held_request_hash)
	WHERE action = 'agent_hold' AND status IN ('pending', 'approving') AND held_request_hash != '';
