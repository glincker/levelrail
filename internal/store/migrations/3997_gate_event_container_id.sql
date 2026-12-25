-- The container that took traffic, so a later check can tell it from a
-- replacement without comparing a node's clock with the control plane's.
ALTER TABLE deploy_gate_events ADD COLUMN container_id TEXT NOT NULL DEFAULT '';
