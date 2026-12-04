-- Process types: extra processes of one build, and a once-per-image release run that gates rollout.
CREATE TABLE service_processes (
    service_name TEXT PRIMARY KEY,
    config       TEXT NOT NULL,
    updated_at   INTEGER NOT NULL
);

CREATE TABLE service_release_runs (
    service_name TEXT NOT NULL,
    image        TEXT NOT NULL,
    status       TEXT NOT NULL,
    owner        TEXT NOT NULL DEFAULT '',
    output       TEXT NOT NULL DEFAULT '',
    started_at   INTEGER NOT NULL,
    finished_at  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (service_name, image)
);

CREATE TRIGGER service_processes_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM service_processes WHERE service_name = OLD.name;
    DELETE FROM service_release_runs WHERE service_name = OLD.name;
END;
