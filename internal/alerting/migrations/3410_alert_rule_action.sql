-- Optional action a firing rule runs once through the app lifecycle or janitor, NULL means none.
ALTER TABLE alert_rules ADD COLUMN action TEXT;
