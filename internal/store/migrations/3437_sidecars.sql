-- Sidecar containers declared in app.yaml, started before and stopped after the app container.
ALTER TABLE desired_services ADD COLUMN sidecars TEXT NOT NULL DEFAULT '';
