-- Which provider machine backs a node. owned_firewall_rules holds the rules Levelrail created on the machine's firewall, because the provider has no marker for them.
CREATE TABLE node_provider_links (
	node_id              TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
	account_id           TEXT NOT NULL,
	provider             TEXT NOT NULL,
	machine_id           TEXT NOT NULL,
	last_seen_at         TEXT,
	missing_since        TEXT,
	last_state           TEXT NOT NULL DEFAULT '',
	profile_id           TEXT NOT NULL DEFAULT '',
	owned_firewall_rules TEXT NOT NULL DEFAULT '[]',
	created_at           TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_node_provider_links_machine ON node_provider_links (account_id, machine_id);
