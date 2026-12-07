-- Measured use just before a sleep; NULL means no sample, never a limit.
ALTER TABLE sleep_events ADD COLUMN memory_bytes INTEGER;
ALTER TABLE sleep_events ADD COLUMN cpu_percent REAL;
