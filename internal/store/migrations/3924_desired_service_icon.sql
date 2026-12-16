-- Per app dashboard icon name from the brand icon catalog; empty means the image-derived default.
ALTER TABLE desired_services ADD COLUMN icon TEXT NOT NULL DEFAULT '';
