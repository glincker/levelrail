-- Rollout drain delay, a Go duration; empty inherits the setting default, which is off.
ALTER TABLE rollout_policies ADD COLUMN drain_delay TEXT NOT NULL DEFAULT '';
