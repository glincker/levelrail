-- Per subject CPU hysteresis and cooldown, so a restart does not re-send.
ALTER TABLE alert_rules ADD COLUMN cpu_state TEXT NOT NULL DEFAULT '';
