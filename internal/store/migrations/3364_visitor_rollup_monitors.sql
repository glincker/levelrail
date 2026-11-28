-- Probe requests, human page views and estimated sessions per hour, so stored windows
-- separate monitors from bots. Older rows keep zeros and their probes stay under bots.
ALTER TABLE visitor_rollups ADD COLUMN n_monitor INTEGER NOT NULL DEFAULT 0;
ALTER TABLE visitor_rollups ADD COLUMN views     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE visitor_rollups ADD COLUMN sessions  INTEGER NOT NULL DEFAULT 0;
