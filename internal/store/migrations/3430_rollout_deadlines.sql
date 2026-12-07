-- Rollout progress deadline and min ready time, Go durations; empty inherits the env default.
ALTER TABLE rollout_policies ADD COLUMN progress_deadline TEXT NOT NULL DEFAULT '';
ALTER TABLE rollout_policies ADD COLUMN min_ready TEXT NOT NULL DEFAULT '';
