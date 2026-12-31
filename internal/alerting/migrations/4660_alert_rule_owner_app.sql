-- The app that created a database scoped rule; empty means no app owns it.
ALTER TABLE alert_rules ADD COLUMN owner_app TEXT NOT NULL DEFAULT '';
