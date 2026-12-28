-- Containers a deploy stopped for its new release, written before the stop so they can be kept and started again.
CREATE TABLE released_containers (
    container_id   TEXT PRIMARY KEY,
    service_name   TEXT NOT NULL,
    container_name TEXT NOT NULL,
    released_at    INTEGER NOT NULL
);

CREATE INDEX idx_released_containers_service ON released_containers (service_name, released_at);

CREATE TRIGGER released_containers_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM released_containers WHERE service_name = OLD.name;
END;
