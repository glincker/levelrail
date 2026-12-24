-- Who allowed an app to copy a database into its previews and branch deploys.
-- Pushes have no caller, so this principal's access is checked again at use.
-- Settings saved earlier have no row and are refused until saved again.
CREATE TABLE database_seed_grants (
    app_name       TEXT NOT NULL,
    database_name  TEXT NOT NULL,
    principal_type TEXT NOT NULL,
    principal_id   TEXT NOT NULL,
    created_at     TEXT NOT NULL,
    PRIMARY KEY (app_name, database_name)
);
