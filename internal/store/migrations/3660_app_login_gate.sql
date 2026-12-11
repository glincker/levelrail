-- One sign-in switch per app; per-domain domain_auth_gate rows still win.
CREATE TABLE app_login_gate (
    app          TEXT PRIMARY KEY,
    enabled      INTEGER NOT NULL DEFAULT 0,
    allow_preset TEXT NOT NULL DEFAULT 'app_viewers',
    updated_at   TEXT NOT NULL
);
