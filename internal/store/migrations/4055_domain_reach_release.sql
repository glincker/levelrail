-- domain_reach (3961) was not released with its domain, so a reused host kept the old owner's override.
-- No BEFORE INSERT guard: detection and DNS-01 requests also cover hosts outside the owner tables.

CREATE TRIGGER service_domains_release_reach AFTER DELETE ON service_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_reach WHERE domain = OLD.domain;
END;

CREATE TRIGGER standalone_domains_release_reach AFTER DELETE ON standalone_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_reach WHERE domain = OLD.domain;
END;

CREATE TRIGGER static_site_domains_release_reach AFTER DELETE ON static_site_domains
WHEN NOT EXISTS (SELECT 1 FROM service_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM standalone_domains WHERE domain = OLD.domain)
	AND NOT EXISTS (SELECT 1 FROM static_site_domains WHERE domain = OLD.domain)
BEGIN
	DELETE FROM domain_reach WHERE domain = OLD.domain;
END;
