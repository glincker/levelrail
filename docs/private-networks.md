---
title: "Private networks and allow rules"
description: "Group apps into named private networks, allow specific app to app paths, and fix blocked paths from the dashboard, CLI or API."
"og:url": "https://docs.levelrail.com/private-networks"
---

Every app already runs on its own Docker network, so two apps cannot reach each
other by default. Private networks and allow rules let you choose who can talk to
whom, and show the result as a map.

Open **Network, Private networks and rules** in the dashboard.

## Concepts

- **Private network**: a named Docker network. Apps you add as members can reach each other.
- **Default deny**: a private network flag. Members are isolated from each other until a rule allows a pair.
- **Allow rule**: lets two apps reach each other across network boundaries. Rules work in both directions at the network level.

## How it is enforced

- **Same node**: the control plane creates one Docker network per private network and per rule, and attaches the apps' containers to it through the Docker Engine API. It re-applies every reconcile pass, so redeployed containers are attached again and removed rules are detached.
- **Across nodes**: apps on other nodes are found through mesh DNS. Members of a default-deny network with no rule naming them are left out of mesh DNS, so their names stop resolving. This gates name resolution, it is not a packet filter.
- **Limits**: rules are app level, not per port. Direct IP access across the mesh is not filtered.

## Names members resolve

On a shared private network or allow rule, each member's containers answer to:

- the app name, for example `kafka`. For a stack with several services it resolves to any of them.
- for a stack service, the service name, for example `kafka-1`.

A name, the app name included, is withheld when another app claims it: the same service name in another member stack, an app, service or extra internal DNS name registered elsewhere, or a sibling service name a member already resolves. Names starting `db-` (managed databases) and `localhost` are always withheld. Withheld names show as `withheld` in `member_names`; rename the app or service to get one back.

`private-networks list` and `GET /api/v1/private-networks` (`member_names`) show the names. A running attachment that lacks them is reconnected once. Members of a default-deny network resolve each other only through allow rules. Aliases are set on the control plane's own Docker only: containers on other nodes join without them. One-off and scheduled job containers can look names up but do not answer to them.

## The map

Green lines are allowed, red dashed lines are blocked, and amber lines mean the
policy and what runs on Docker disagree. Blocked paths between apps of the same
project show a **Allow** button that creates the rule. Amber paths show **Re-apply**.

If an app calls another at the wrong address or without a rule, see
[apps calling apps](apps-calling-apps.md).

## CLI

```
levelrail-cli private-networks list     # includes the DNS names members resolve
levelrail-cli private-networks map
levelrail-cli private-networks create backend --members api,worker --default-deny
levelrail-cli private-networks set backend --members api,worker,cron
levelrail-cli private-networks add backend cron          # keeps the other members
levelrail-cli private-networks add backend --project <project-id> --dry-run
levelrail-cli private-networks remove backend cron
levelrail-cli private-networks allow web api --note "frontend calls the API"
levelrail-cli private-networks deny <rule-id>
levelrail-cli private-networks apply
levelrail-cli private-networks delete backend
```

### Add or remove apps

`add` and `remove` change only the apps you name. `set` replaces the whole member list.

- The plan shows each app's networks now and after, which apps it newly reaches, or which connections a removal cuts and whether they are observed as connected. No app restarts.
- It asks once. Use `--yes` in scripts, `--dry-run` to change nothing, and `--json` for one JSON document.
- Protected apps and preview apps are listed and left alone.
- Name the app, not one of its services. A stack counts as protected when one of its services is.
- With default deny the plan says when a name stops or starts resolving for apps on other nodes.
- `--project` covers the apps you can see in that project now. Apps created later are not added.
- With default deny, a new member reaches nobody until a rule exists. The plan prints the `allow` commands and does not run them.
- The network is read again before each app is saved. If it changed since the plan, the app is left alone.
- The command exits non-zero when an app failed or was skipped as changed, or when rules are saved but not enforced.
- The server needs your write access to every member, also the ones already there.

## API

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/private-networks` | Networks and rules |
| `POST /api/v1/private-networks` | Create a network |
| `PUT /api/v1/private-networks/{id}` | Replace members and default deny |
| `DELETE /api/v1/private-networks/{id}` | Delete a network |
| `POST /api/v1/private-networks/rules` | Add an allow rule |
| `DELETE /api/v1/private-networks/rules/{id}` | Remove a rule |
| `GET /api/v1/private-networks/map` | Apps, paths, verdicts and fixes |
| `POST /api/v1/private-networks/apply` | Re-apply enforcement now |

Changes need root. Reads need the read ability.
