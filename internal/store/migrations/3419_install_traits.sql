-- Facts about how this install started, decided once. An install holding any history before this
-- migration is "upgraded", so the telemetry disk budget does not start deleting on it by itself.
CREATE TABLE install_traits (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

INSERT INTO install_traits (name, value)
SELECT 'origin', CASE
    WHEN EXISTS (SELECT 1 FROM users)
      OR EXISTS (SELECT 1 FROM desired_services)
      OR EXISTS (SELECT 1 FROM upgrade_history)
      OR EXISTS (SELECT 1 FROM audit_log)
      OR EXISTS (SELECT 1 FROM runtime_settings)
    THEN 'upgraded' ELSE 'new' END;
