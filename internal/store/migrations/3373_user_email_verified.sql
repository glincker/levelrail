-- Accounts created from an open invite link start unverified; every existing row keeps today's behaviour.
ALTER TABLE users ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 1;
