# Hetzner Cloud hub

Connect a Hetzner Cloud project to see its servers, firewalls, volumes, floating IPs and primary IPs next to your other hubs.

## Connect

1. In the Hetzner Cloud console open your project, then Security, API tokens, and create a token with the Read permission. A read-only token is enough.
2. Store it in Levelrail, from a file or stdin so it never lands in shell history:

```
levelrail-cli hub hetzner connect --token-file ./token
echo "$TOKEN" | levelrail-cli hub hetzner connect --token-file -
```

Connecting needs the root ability. The token is encrypted at rest in the secret store and is never returned by the API, logged or shown again.

Hetzner does not expose the project name through a token, so the status shows the token check instead: `active` (every inventory kind is readable), `limited` (some kinds are not readable, listed as `missing_kinds`) or `invalid`.

## Status

```
levelrail-cli hub hetzner status
levelrail-cli hub hetzner recheck
levelrail-cli hub hetzner disconnect
```

`status` reads the stored result and does not call Hetzner. `recheck` runs the check again.

## Inventory

```
levelrail-cli hub hetzner inventory --kind servers --limit 50 --offset 0
```

Kinds are `servers`, `firewalls`, `volumes`, `floating_ips` and `primary_ips`. Every row has the same shape across providers: `provider`, `kind`, `id`, `name`, `status`, `location`, `labels`, `created_at` and a flat `attrs` map. The response carries `total`, `limit`, `offset` and a `meta` block with cache freshness. Empty results are `[]`.

Lists are served from a short cache. Set its lifetime with the runtime setting `hetzner.cache_ttl_secs`; connecting or disconnecting clears it.

## API

| Route | Ability |
| --- | --- |
| `GET /api/v1/hetzner` | root |
| `PUT /api/v1/hetzner` | root |
| `DELETE /api/v1/hetzner` | root |
| `POST /api/v1/hetzner/recheck` | root |
| `GET /api/v1/hetzner/inventory?kind=` | root |
