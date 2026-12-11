-- One sending provider per app: the SMTP_* names are fixed. No credential is
-- copied, it is read from the provider's secrets at container create.
CREATE TABLE app_email_attachments (
    app_name     TEXT PRIMARY KEY REFERENCES desired_services(name) ON DELETE CASCADE,
    provider_id  TEXT NOT NULL,
    from_address TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL
);
