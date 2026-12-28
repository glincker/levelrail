-- Stored sample count per app, so a scrape does not count them all. NULL means recount.
ALTER TABLE app_metrics_targets ADD COLUMN stored_rows INTEGER;
