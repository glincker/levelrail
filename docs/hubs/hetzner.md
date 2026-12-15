---
title: "Hetzner Cloud hub"
description: "Connect a Hetzner Cloud project to see its servers, firewalls, volumes, floating IPs and primary IPs next to your other hubs."
---

Connect a Hetzner Cloud project to see its servers, firewalls, volumes, floating IPs and primary IPs next to your other hubs.

## Connect

1. In the Hetzner Cloud console open your project, then Security, API tokens, and create a token with the Read permission to browse the project, or Read and Write to run the write verbs below.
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

## Write verbs

With a Read and Write token the hub runs explicit operator requests on existing resources. It never creates or resizes servers. Every write needs the root ability and answers a Hetzner action id. Nothing waits for it: poll with `action get`.

```
levelrail-cli hub hetzner server poweron 7
levelrail-cli hub hetzner server reboot 7
levelrail-cli hub hetzner server shutdown 7 --otp 123456
levelrail-cli hub hetzner server labels 7 --label env=prod --label team=web
levelrail-cli hub hetzner server delete 7 --confirm web-1 --otp 123456
levelrail-cli hub hetzner firewall rules-set 12 --file rules.json --otp 123456
levelrail-cli hub hetzner action get 42
```

Every write takes `--dry-run`: it reads the current state from Hetzner, prints the plan and changes nothing. The plan holds `resource`, `current`, `change`, `critical` and `step_up` with `required` and `reason`. `--json` prints the raw answer.

| Verb | Step-up |
| --- | --- |
| `poweron`, `reboot`, `labels` | no |
| `shutdown` | yes |
| `delete` | yes, and `--confirm` must equal the server name |
| `rules-set` | yes when the new list removes or changes a current rule |

Step-up means a fresh authenticator code (`--otp`) or a dashboard grant. A dry run never needs it and reports whether the real write will. The rules file is a JSON array of rules (`direction`, `protocol`, `port`, `source_ips`, `destination_ips`, `description`) and replaces the whole list. Labels replace the whole label set.

Each real write adds one audit row (`hetzner.server.poweron`, `hetzner.server.shutdown`, `hetzner.server.reboot`, `hetzner.server.labels`, `hetzner.server.delete`, `hetzner.firewall.rules_set`) with the resource kind, id, name and result. Dry runs are not audited and no row holds the token.

## API

| Route | Ability |
| --- | --- |
| `GET /api/v1/hetzner` | root |
| `PUT /api/v1/hetzner` | root |
| `DELETE /api/v1/hetzner` | root |
| `POST /api/v1/hetzner/recheck` | root |
| `GET /api/v1/hetzner/inventory?kind=` | root |
| `POST /api/v1/hetzner/servers/{id}/actions/{action}` | root |
| `PATCH /api/v1/hetzner/servers/{id}/labels` | root |
| `PUT /api/v1/hetzner/firewalls/{id}/rules` | root |
| `DELETE /api/v1/hetzner/servers/{id}` | root |
| `GET /api/v1/hetzner/actions/{id}` | root |
