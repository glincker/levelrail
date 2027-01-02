-- Lets a status webhook belong to one status page, so it gets only that page's events.
ALTER TABLE status_webhooks ADD COLUMN page_id TEXT NOT NULL DEFAULT '';
