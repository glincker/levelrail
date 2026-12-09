-- Nap sleep mode pauses containers instead of removing them; app_nap holds where each service is in one.
ALTER TABLE app_sleep ADD COLUMN sleep_mode TEXT NOT NULL DEFAULT 'deep';
CREATE TABLE app_nap (service_name TEXT PRIMARY KEY, state TEXT NOT NULL);
CREATE TRIGGER app_nap_drop_with_service AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_nap WHERE service_name = old.name;
END;
