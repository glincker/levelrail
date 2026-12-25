-- The app group (apps.id) that deployed the site. Empty on rows written before this
-- column, and on sites whose app has a service row of the same name.
ALTER TABLE static_sites ADD COLUMN owner TEXT NOT NULL DEFAULT '';
