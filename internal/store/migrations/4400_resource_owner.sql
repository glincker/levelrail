-- Who to ask about an app or database, shown next to its notes and in its alerts.
ALTER TABLE resource_notes ADD COLUMN owner TEXT NOT NULL DEFAULT '';
