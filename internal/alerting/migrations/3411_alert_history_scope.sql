-- Typed resource a warning row belongs to, such as app:web or domain:example.com. Empty means the whole server.
ALTER TABLE alert_history ADD COLUMN scope TEXT NOT NULL DEFAULT '';
