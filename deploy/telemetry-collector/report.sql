-- Active control planes: seen in the last 7 days and not uninstalled.
-- One row per version, plus the total as '(all)'.
WITH active AS (
  SELECT version FROM instances
  WHERE last_event != 'uninstall' AND last_seen >= date('now', '-7 day')
)
SELECT '(all)' AS version, COUNT(*) AS control_planes FROM active
UNION ALL
SELECT * FROM (SELECT version, COUNT(*) FROM active GROUP BY version ORDER BY COUNT(*) DESC, version);
