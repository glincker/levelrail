-- whats_new offers the flow once to accounts that predate it opening by itself. Finishing or dismissing clears it for good.
ALTER TABLE user_onboarding ADD COLUMN whats_new INTEGER NOT NULL DEFAULT 0;
UPDATE user_onboarding SET whats_new = 1 WHERE auto_open = 0 AND state NOT IN ('completed', 'dismissed');
