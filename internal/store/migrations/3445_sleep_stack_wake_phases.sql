-- Stack sleep is on by default from here; an install that already sleeps apps keeps per service sleep.
INSERT INTO install_traits (name, value)
SELECT 'sleep_stack', 'off' WHERE EXISTS (SELECT 1 FROM app_sleep WHERE idle_minutes > 0);
ALTER TABLE sleep_events ADD COLUMN app_ready_ms INTEGER;
ALTER TABLE sleep_events ADD COLUMN route_ms INTEGER;
