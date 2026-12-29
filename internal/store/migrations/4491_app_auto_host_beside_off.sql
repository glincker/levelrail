-- Apps that already had their own domain when the automatic address began to
-- stay beside one. A row keeps them on their own domains until someone turns
-- the automatic hostname on. Apps given a domain later have no row.
CREATE TABLE app_auto_host_beside_off (
    app_name TEXT PRIMARY KEY
);

INSERT OR IGNORE INTO app_auto_host_beside_off (app_name)
SELECT service_name FROM service_domains
UNION
SELECT service_name FROM service_environment_domains
UNION
SELECT name FROM desired_services WHERE domains NOT IN ('', '[]', 'null')
UNION
SELECT name FROM recently_deleted WHERE kind = 'app';
