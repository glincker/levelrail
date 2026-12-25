-- A template says which variables its app reads for mail, and an app whose first visitor becomes admin stays behind the sign-in until setup is done.
-- An empty env_map keeps the SMTP_* names of attachments made before this column.
ALTER TABLE app_email_attachments ADD COLUMN env_map TEXT NOT NULL DEFAULT '';
ALTER TABLE app_login_gate ADD COLUMN setup_hold INTEGER NOT NULL DEFAULT 0;
