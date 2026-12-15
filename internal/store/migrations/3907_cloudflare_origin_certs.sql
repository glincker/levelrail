-- Origin certificates Levelrail issued through Cloudflare. The key lives only in the domain tls-cert secrets.
CREATE TABLE cloudflare_origin_certs (
    id             TEXT PRIMARY KEY,
    org_id         TEXT NOT NULL,
    zone_id        TEXT NOT NULL,
    zone           TEXT NOT NULL DEFAULT '',
    cf_id          TEXT NOT NULL,
    hosts          TEXT NOT NULL DEFAULT '[]',
    key_type       TEXT NOT NULL,
    expires_at     TEXT NOT NULL,
    install_app    TEXT NOT NULL DEFAULT '',
    install_domain TEXT NOT NULL DEFAULT '',
    created_by     TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL
);
CREATE INDEX cloudflare_origin_certs_zone ON cloudflare_origin_certs (org_id, zone_id);
