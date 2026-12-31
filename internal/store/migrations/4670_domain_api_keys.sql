-- Per domain API keys: the gate, its keys and their daily usage counts.
CREATE TABLE domain_key_gates (
	domain TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	header_name TEXT NOT NULL DEFAULT 'X-API-Key',
	updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE domain_api_keys (
	id TEXT PRIMARY KEY,
	domain TEXT NOT NULL,
	name TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	key_prefix TEXT NOT NULL,
	rpm INTEGER NOT NULL DEFAULT 0,
	daily_quota INTEGER NOT NULL DEFAULT 0,
	replaced_by TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL DEFAULT '',
	revoked_at TEXT NOT NULL DEFAULT '',
	last_used_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX domain_api_keys_domain ON domain_api_keys (domain);

CREATE TABLE domain_api_key_usage (
	key_id TEXT NOT NULL,
	day TEXT NOT NULL,
	allowed INTEGER NOT NULL DEFAULT 0,
	limited INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (key_id, day)
);

CREATE TRIGGER domain_key_gates_owned BEFORE INSERT ON domain_key_gates
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = NEW.domain)
BEGIN
	SELECT RAISE(ABORT, 'FOREIGN KEY constraint failed: domain has no owner');
END;

CREATE TRIGGER domain_api_keys_owned BEFORE INSERT ON domain_api_keys
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = NEW.domain)
BEGIN
	SELECT RAISE(ABORT, 'FOREIGN KEY constraint failed: domain has no owner');
END;

CREATE TRIGGER domain_api_keys_drop_usage AFTER DELETE ON domain_api_keys
BEGIN
	DELETE FROM domain_api_key_usage WHERE key_id = OLD.id;
END;

CREATE TRIGGER service_domains_release_api_keys AFTER DELETE ON service_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_key_gates WHERE domain = OLD.domain;
	DELETE FROM domain_api_keys WHERE domain = OLD.domain;
END;
