-- A changed SSH host key is parked as pending next to the pinned one and never replaces it without an explicit accept.
ALTER TABLE ssh_node_provisions ADD COLUMN pending_host_key_fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_node_provisions ADD COLUMN pending_host_key_type TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_node_provisions ADD COLUMN pending_host_key_seen_at TEXT NOT NULL DEFAULT '';
