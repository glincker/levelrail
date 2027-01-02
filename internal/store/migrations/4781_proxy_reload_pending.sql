-- Proxy container whose route files changed on disk and are not loaded yet.
ALTER TABLE proxy_integration_settings ADD COLUMN reload_container TEXT NOT NULL DEFAULT '';
