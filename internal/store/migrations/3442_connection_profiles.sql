-- Portable descriptions of how to reach a machine or provider account. They never hold a secret value, only the name of a credential. holder is the install key id that currently holds the node, empty when none does.
CREATE TABLE connection_profiles (
	id               TEXT PRIMARY KEY,
	name             TEXT NOT NULL UNIQUE,
	host             TEXT NOT NULL DEFAULT '',
	port             INTEGER NOT NULL DEFAULT 22,
	ssh_user         TEXT NOT NULL DEFAULT '',
	host_key         TEXT NOT NULL DEFAULT '',
	labels           TEXT NOT NULL DEFAULT '{}',
	provider         TEXT NOT NULL DEFAULT 'ssh',
	account_id       TEXT NOT NULL DEFAULT '',
	machine_id       TEXT NOT NULL DEFAULT '',
	credential_name  TEXT NOT NULL DEFAULT '',
	holder           TEXT NOT NULL DEFAULT '',
	created_at       TEXT NOT NULL,
	updated_at       TEXT NOT NULL
);
