-- One row per model attached to an app. The key itself lives in the app's
-- secrets under <env_prefix>_API_KEY.
CREATE TABLE app_model_attachments (
    app_name   TEXT NOT NULL REFERENCES desired_services(name) ON DELETE CASCADE,
    model_name TEXT NOT NULL,
    env_prefix TEXT NOT NULL,
    key_id     TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (app_name, model_name),
    UNIQUE (app_name, env_prefix)
);
