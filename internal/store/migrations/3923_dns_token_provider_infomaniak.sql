-- Infomaniak joins the token DNS providers; the enabled flag needs its row.
INSERT OR IGNORE INTO dns_token_providers (provider) VALUES ('infomaniak');
