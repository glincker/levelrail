-- Credential broker routes per app. Only a reference to an app secret is stored, never its value.
CREATE TABLE app_credential_brokers (
    app          TEXT NOT NULL,
    name         TEXT NOT NULL,
    upstream     TEXT NOT NULL,
    header       TEXT NOT NULL,
    value_prefix TEXT NOT NULL DEFAULT '',
    secret_name  TEXT NOT NULL,
    base_url_env TEXT NOT NULL DEFAULT '',
    key_env      TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    PRIMARY KEY (app, name)
);
