---
title: "Hub inventory"
description: "One read-only view of what you run where across every connected hub: servers, firewalls or security groups, networks, volumes, DNS zones and load balancers."
---

One read-only view of what you run where across every connected hub: servers, firewalls or security groups, networks, volumes, DNS zones and load balancers.

## What it shows

Each row has the hub, kind, id, name, region, state, public and private address, labels, the monthly cost when the hub reports one, and a link to the hub page. A row is marked linked when its address matches a registered node, or when it carries a `levelrail.node` or `levelrail.app` label.

The view reuses each hub's own cached reads and respects that hub's cache time, so opening it adds no extra provider calls. A hub that is not connected is skipped. A hub that fails is listed under `errors` and the rest of the rows still load.

Cost is only filled where the provider reports it (DigitalOcean droplets today). The total in the summary adds up the rows that have a cost.

## Dashboard

Open Hubs, then Inventory across hubs (`/hubs/inventory`). Filter by hub, kind, region, text or unlinked objects. The strip on top shows counts per hub and kind and the total monthly cost when known.

## CLI

```
levelrail-cli hub inventory [--hub ID] [--kind K] [--region R] [--q TEXT] [--unlinked] [--limit N] [--offset N] [--json]
```

## API

`GET /api/v1/hubs/inventory` (root ability) with the query parameters `hub`, `kind`, `region`, `q`, `unlinked=true`, `limit` and `offset`. The unpaged match count is in the `X-Total-Count` header and in `total`. The body also carries `summary` (`by_hub`, `by_kind`, `monthly_cost`) and `errors` (`hub`, `error`).
