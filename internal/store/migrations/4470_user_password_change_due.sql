-- Set while a user holds a temporary password issued on the server, cleared when they choose their own.
ALTER TABLE users ADD COLUMN password_change_due INTEGER NOT NULL DEFAULT 0;
