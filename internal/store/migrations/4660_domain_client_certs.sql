-- A domain that accepts only visitors holding a client certificate signed by
-- this CA. ca_pem holds public certificates only, never a private key.
CREATE TABLE domain_client_certs (
	domain TEXT PRIMARY KEY,
	ca_pem TEXT NOT NULL
);

CREATE TRIGGER domain_client_certs_owned BEFORE INSERT ON domain_client_certs
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = NEW.domain)
	AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = NEW.domain)
	AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = NEW.domain)
BEGIN
	SELECT RAISE(ABORT, 'FOREIGN KEY constraint failed: domain has no owner');
END;

CREATE TRIGGER service_domains_release_client_cert AFTER DELETE ON service_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_client_certs WHERE domain = OLD.domain;
END;

CREATE TRIGGER standalone_domains_release_client_cert AFTER DELETE ON standalone_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_client_certs WHERE domain = OLD.domain;
END;

CREATE TRIGGER static_site_domains_release_client_cert AFTER DELETE ON static_site_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain) AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_client_certs WHERE domain = OLD.domain;
END;
