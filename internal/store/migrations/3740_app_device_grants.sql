-- Host devices an instance admin granted to an app on one node.
CREATE TABLE app_device_grants (
    app        TEXT NOT NULL,
    node_id    TEXT NOT NULL,
    path       TEXT NOT NULL,
    granted_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (app, node_id, path)
);

CREATE TRIGGER app_device_grants_forget AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_device_grants WHERE app = OLD.name;
END;
