-- Optional password for the public status page: a bcrypt hash, empty when the page is open.
ALTER TABLE status_page_settings ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';
