-- Per-app workload identity: signed OIDC tokens written into the running app.
CREATE TABLE app_workload_identity (
    app         TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL DEFAULT 0,
    audiences   TEXT NOT NULL DEFAULT '[]',
    ttl_seconds INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TRIGGER app_workload_identity_forget AFTER DELETE ON desired_services
BEGIN
    DELETE FROM app_workload_identity WHERE app = OLD.name;
END;
