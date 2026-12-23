-- auto_open marks who is shown the first-run flow unprompted. Accounts that exist now are not.
ALTER TABLE user_onboarding ADD COLUMN auto_open INTEGER NOT NULL DEFAULT 1;
UPDATE user_onboarding SET auto_open = 0;
INSERT INTO user_onboarding (user_id, updated_at, auto_open)
SELECT id, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), 0 FROM users
WHERE id NOT IN (SELECT user_id FROM user_onboarding);
