-- Volumes attached from now on wait here for the backup scheduler to protect them.
-- Triggers cover every write path, and rows that already exist never enter the queue.
CREATE TABLE volume_protect_pending (
    service_name TEXT NOT NULL,
    docker_name  TEXT NOT NULL,
    PRIMARY KEY (service_name, docker_name)
);

CREATE TRIGGER volume_protect_on_insert AFTER INSERT ON desired_services
BEGIN
    INSERT OR IGNORE INTO volume_protect_pending (service_name, docker_name)
    SELECT NEW.name, json_extract(j.value, '$.name')
    FROM json_each(NEW.volumes) j
    WHERE j.type = 'object' AND json_extract(j.value, '$.name') IS NOT NULL
      AND IFNULL(json_extract(j.value, '$.owner'), '') = '';
END;

CREATE TRIGGER volume_protect_on_update AFTER UPDATE OF volumes ON desired_services
WHEN NEW.volumes IS NOT OLD.volumes
BEGIN
    INSERT OR IGNORE INTO volume_protect_pending (service_name, docker_name)
    SELECT NEW.name, json_extract(j.value, '$.name')
    FROM json_each(NEW.volumes) j
    WHERE j.type = 'object' AND json_extract(j.value, '$.name') IS NOT NULL
      AND IFNULL(json_extract(j.value, '$.owner'), '') = ''
      AND json_extract(j.value, '$.name') NOT IN (
          SELECT json_extract(o.value, '$.name') FROM json_each(OLD.volumes) o
          WHERE o.type = 'object' AND json_extract(o.value, '$.name') IS NOT NULL);
END;

-- One weekly check and prune record per incremental repository (a target).
CREATE TABLE restic_repo_checks (
    target_id   TEXT PRIMARY KEY,
    last_run_at TEXT NOT NULL,
    subset      INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT NOT NULL DEFAULT ''
);
