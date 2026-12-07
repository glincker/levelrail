-- Pre-deploy commands that succeeded for an exact image, so block mode can re-create that release unchanged.
CREATE TABLE service_predeploy_runs (
    service_name TEXT NOT NULL,
    release_id   TEXT NOT NULL,
    command_hash TEXT NOT NULL,
    ran_at       INTEGER NOT NULL,
    PRIMARY KEY (service_name, release_id, command_hash)
);

CREATE TRIGGER service_predeploy_runs_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM service_predeploy_runs WHERE service_name = OLD.name;
END;
