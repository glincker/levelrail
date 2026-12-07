-- The services a stack sleep stopped, so its wake restarts exactly those.
ALTER TABLE app_sleep ADD COLUMN stack_members TEXT NOT NULL DEFAULT '[]';
-- A row asleep across the upgrade never recorded its stack, so its wake falls back to the whole stack.
UPDATE app_sleep SET stack_members = 'null' WHERE sleeping = 1;
