-- What a CLI token's machine last reported (parsed OS, architecture, version), shown in token lists and never used for authorization.
ALTER TABLE api_token_bindings ADD COLUMN client_os TEXT NOT NULL DEFAULT '';
ALTER TABLE api_token_bindings ADD COLUMN client_arch TEXT NOT NULL DEFAULT '';
ALTER TABLE api_token_bindings ADD COLUMN client_version TEXT NOT NULL DEFAULT '';
