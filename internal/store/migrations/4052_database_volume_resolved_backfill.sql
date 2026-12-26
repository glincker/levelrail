-- A database that already got a container may hold live data, so a stale
-- discard choice must never delete its volume after an upgrade.
UPDATE desired_databases SET volume_resolved = 1,
    existing_volume = CASE existing_volume WHEN 'discard' THEN '' ELSE existing_volume END
WHERE volume_resolved = 0 AND EXISTS (
    SELECT 1 FROM database_provision_events e
    WHERE e.database_name = desired_databases.name
      AND e.step IN ('create_container', 'start', 'ready')
      AND e.status = 'done'
);
