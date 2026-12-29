-- Instances left behind by purged apps go first; a name still in its undo window keeps its own.
UPDATE backup_history SET instance_id = '' WHERE resource_kind = 'volume' AND service_name IN (
    SELECT name FROM service_instances
    WHERE name NOT IN (SELECT name FROM desired_services)
      AND name NOT IN (SELECT name FROM recently_deleted WHERE kind = 'app'));

DELETE FROM service_instances
WHERE name NOT IN (SELECT name FROM desired_services)
  AND name NOT IN (SELECT name FROM recently_deleted WHERE kind = 'app');

-- Ties compose dump runs to the app incarnation that made them, like backup_history.instance_id.
ALTER TABLE compose_service_backup_runs ADD COLUMN instance_id TEXT NOT NULL DEFAULT '';

INSERT OR IGNORE INTO service_instances (name, instance_id)
SELECT s.name, lower(hex(randomblob(8))) FROM desired_services s
WHERE EXISTS (SELECT 1 FROM compose_service_backup_runs r
    WHERE r.app = s.app_id AND (s.name = r.app || '-' || r.service OR s.name = r.service));

UPDATE compose_service_backup_runs SET instance_id = COALESCE((
    SELECT i.instance_id FROM desired_services s JOIN service_instances i ON i.name = s.name
    WHERE s.app_id = compose_service_backup_runs.app
      AND (s.name = compose_service_backup_runs.app || '-' || compose_service_backup_runs.service
        OR s.name = compose_service_backup_runs.service)
    ORDER BY s.name = compose_service_backup_runs.app || '-' || compose_service_backup_runs.service DESC LIMIT 1
), '');
