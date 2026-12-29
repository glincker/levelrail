-- The apps a database restore keeps stopped. 'paused' refuses every other start; 'left' means the app
-- could not be started again and only stays for the restore's history. resume is 0 when the app was
-- already stopped or asleep, or was stopped by hand meanwhile.
CREATE TABLE restore_app_pauses (
    restore_id   TEXT NOT NULL,
    service_name TEXT NOT NULL,
    resume       INTEGER NOT NULL,
    state        TEXT NOT NULL,
    PRIMARY KEY (restore_id, service_name)
);

CREATE INDEX idx_restore_app_pauses_service ON restore_app_pauses (service_name, state);

CREATE TRIGGER restore_app_pauses_app_cleanup AFTER DELETE ON desired_services
BEGIN
    DELETE FROM restore_app_pauses WHERE service_name = OLD.name;
END;

CREATE TRIGGER restore_app_pauses_history_cleanup AFTER DELETE ON restore_history
BEGIN
    DELETE FROM restore_app_pauses WHERE restore_id = OLD.id AND state <> 'paused';
END;
