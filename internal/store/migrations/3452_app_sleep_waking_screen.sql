-- waking_screen decides whether a visitor of a sleeping app sees the waking page; it supersedes hold_page_loads.
ALTER TABLE app_sleep ADD COLUMN waking_screen TEXT NOT NULL DEFAULT 'auto';
UPDATE app_sleep SET waking_screen = 'always' WHERE hold_page_loads = 0;
