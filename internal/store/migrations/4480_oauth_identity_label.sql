-- What the linked provider account is called, shown to its owner only. Never used for lookup.
ALTER TABLE user_oauth_identities ADD COLUMN account_label TEXT NOT NULL DEFAULT '';
