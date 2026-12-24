-- A rule in dry run counts what it would stop and stops nothing.
ALTER TABLE edge_firewall_rules ADD COLUMN dry_run INTEGER NOT NULL DEFAULT 0;
