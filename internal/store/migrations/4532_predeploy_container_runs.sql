-- The pre-deploy command run of each container, so an adopted container can show its command really finished.
CREATE TABLE predeploy_container_runs (
    container_id TEXT PRIMARY KEY,
    service_name TEXT NOT NULL,
    release_id   TEXT NOT NULL,
    command_hash TEXT NOT NULL,
    status       TEXT NOT NULL,
    started_at   INTEGER NOT NULL
);

CREATE INDEX idx_predeploy_container_runs_service ON predeploy_container_runs (service_name, started_at);

CREATE TRIGGER predeploy_container_runs_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM predeploy_container_runs WHERE service_name = OLD.name;
END;
