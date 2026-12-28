-- security.txt and app link files set per app domain, served by the ingress.
CREATE TABLE app_wellknown_files (
	app TEXT NOT NULL,
	domain TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('security.txt', 'apple-app-site-association', 'assetlinks.json')),
	content TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (app, domain, kind)
);

-- A file goes when its domain leaves the app; environment domains are claimed here too.
CREATE TRIGGER app_wellknown_files_domain_released AFTER DELETE ON service_domains BEGIN
	DELETE FROM app_wellknown_files WHERE app = OLD.service_name AND domain = OLD.domain;
END;

CREATE TRIGGER app_wellknown_files_domain_moved AFTER UPDATE OF service_name ON service_domains
WHEN OLD.service_name <> NEW.service_name BEGIN
	DELETE FROM app_wellknown_files WHERE app = OLD.service_name AND domain = OLD.domain;
END;

-- A new app of the same name must not inherit the old one's files.
CREATE TRIGGER app_wellknown_files_service_gone AFTER DELETE ON desired_services BEGIN
	DELETE FROM app_wellknown_files WHERE app = OLD.name;
END;
