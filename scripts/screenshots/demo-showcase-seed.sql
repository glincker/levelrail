-- Marketing captures only, applied to a scratch demo database: a settled install
-- with every app running, so the start view shows the product rather than setup work.
INSERT OR IGNORE INTO setup_guide_settings (id, hidden) VALUES (1, 1);
UPDATE setup_guide_settings SET hidden = 1;
DELETE FROM deploy_approvals;
DELETE FROM static_site_domains;
DELETE FROM static_site_settings;
DELETE FROM static_sites;
DELETE FROM desired_services WHERE name IN ('legacy-cms', 'acme-landing', 'acme-handbook');
DELETE FROM deploy_attempts WHERE service_name IN ('legacy-cms', 'acme-landing', 'acme-handbook');
