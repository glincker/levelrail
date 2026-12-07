-- A tunnel enabled while its old beta switch was off must not start on upgrade. Boot reads
-- the row once (the switch could also come from the environment) and then removes it.
CREATE TABLE cloudflare_tunnel_upgrade (
    id INTEGER PRIMARY KEY CHECK (id = 1)
);

INSERT INTO cloudflare_tunnel_upgrade (id)
SELECT 1 FROM cloudflare_tunnel_settings
WHERE enabled = 1
  AND NOT EXISTS (SELECT 1 FROM beta_feature_settings WHERE feature = 'cloudflare-tunnel' AND enabled = 1);
