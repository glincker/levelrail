-- The browser session a login link moves elsewhere; it ends once the link has signed in. Empty for older links.
ALTER TABLE login_links ADD COLUMN mint_session_id TEXT NOT NULL DEFAULT '';
