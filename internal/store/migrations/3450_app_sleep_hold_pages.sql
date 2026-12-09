-- Holds browser page loads until a sleeping app is ready; on unless an owner turns it off.
ALTER TABLE app_sleep ADD COLUMN hold_page_loads INTEGER NOT NULL DEFAULT 1;
