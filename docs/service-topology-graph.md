---
title: "Project topology graph"
description: Read a project's topology diagram, what each node and edge represents, and exactly which stored field each edge is derived from.
"og:url": "https://docs.levelrail.com/service-topology-graph"
---

The **Topology** page (`/projects/$id/topology`, linked from a project's own detail page) draws a project's apps, databases, and shared volumes as a diagram, with lines representing every relationship between them. It is read-only and requires no configuration: every fact on the page already exists in the project's desired state, just arranged as a graph instead of a list.

[Network topology](/network-topology) groups everything on the mesh by node and draws only app-to-database connections. This page is scoped to one project, groups by resource kind, and draws every edge kind the project's configuration carries: database bindings, service dependencies, shared volumes, and egress allow-rules.

## What you see

An interactive canvas. Drag the background to pan, scroll to pan or hold Ctrl or Cmd while scrolling to zoom, and drag any box to rearrange it. Columns start as **Domains**, **Apps**, **Databases** and **Volumes**. Each app and database box shows the same status dot used everywhere else in the dashboard (healthy, deploying, failed, no status), refreshed every few seconds, so a deploy in flight is visible without leaving the page.

Click a box to open a side panel with its connections and quick links (overview, logs, deploys and rollback, domains, metrics). Positions are remembered per project in this browser; **Reset layout** returns to the default arrangement. Large projects stay responsive because boxes and lines outside the visible area are not drawn until you pan to them.

Keyboard: Tab to the canvas, arrow keys pan, plus and minus zoom. Tab to a box, then arrow keys nudge it (hold Shift for bigger steps), Enter opens its panel, Escape closes it.

## What each edge means

Every edge is derived from one specific field on the project's apps and databases. None are inferred or illustrative: an edge only appears when the underlying configuration actually declares the relationship.

| Edge | Drawn from | Example |
| --- | --- | --- |
| Database binding | An app's `env: { FOO: { from: "db.field" } }` binding ([`EnvVar` reference](/app-spec-reference#envvar-an-entry-under-env)), or a direct database attachment made via `levelrail-cli apps connect` ([Connecting apps to databases](/connecting-apps-to-databases)) | `web` reads `DATABASE_URL` from database `main` |
| Depends on | An app's `dependsOn:` list, resolved the same way the reconciler resolves it before starting a container: the dependency must be a real sibling service in the same multi-service app | `web` depends on `worker` |
| Volume attachment | A named Docker volume an app mounts (`PUT /apps/{name}/volumes`, or `app.yaml`'s `volumes:` block). Two apps that happen to mount the same volume name render as one shared volume box, not two | `web` mounts `app-web-uploads` |
| Routing | A domain listed in an app's `domains:`. The domain box points at the app that serves it | `shop.example.com` routes to `web` |
| Load balances | An app with a [load balancer](/api-reference) configured. The load balancer box points at the app it balances | `web` has a balancer in front of it |
| Runs on | The fleet node an app or database is placed on. The app or database box points at the node box | `main` runs on `edge-1` |
| Egress allow-rule | An entry in an app's [egress policy](/api-reference) allowlist, but only when that entry's host matches a domain another app in the same project actually owns. An allow-listed third-party host (the common case, e.g. `api.stripe.com`) has nothing to point at in this project and is left off the diagram rather than drawn as a guess | `web` is allowed to reach `admin` over its `admin.example.com` domain |

## Ingress and domain facts

When the project has domains, an **ingress** box (kind `ingress`) points at each domain box with a `routing` edge. Nodes carry an optional `facts` object, filled only from data Levelrail already stores, with no new probes:

| Node | Fact | Meaning |
| --- | --- | --- |
| Domain | `cert_source` | `own` (uploaded), `acme`, `internal` or `proxy`, from the [certificate](/domain-certificates) on file |
| Domain | `cert_status`, `days_left` | The certificate's expiry status and whole days to expiry |
| Domain | `dns_ok`, `dns_records` | Whether Levelrail created DNS records for the domain, and how many. Omitted when DNS tracking is unavailable |
| Domain | `cert_issuer` | The public CA name (`Let's Encrypt`, or `Let's Encrypt (staging)`). Omitted for internal, uploaded and proxy certificates |
| Domain | `cert_wildcard`, `cert_shared_count` | Whether the certificate covers a wildcard name, and how many domains you can see that use the same certificate. A wildcard certificate also matches the hosts under it, so a subdomain covered only by a wildcard certificate now gets certificate facts, which it did not before. The certificate id and serial are never returned |
| App | `deployed`, `last_deploy_at` | Whether the app has at least one succeeded deploy, and when the newest one finished. Lets a client tell never deployed from stopped. Omitted when deploy history is unavailable |
| App | `replicas_desired` | The replica count saved for the app. Running replicas are not part of the response |
| Ingress | `state` | The most urgent certificate status across the domains (`healthy`, `expiring_soon`, `expired`), or `no_certificate` |
| Ingress | `days_left` | The fewest days to expiry across the domains |

A `routing` edge from a domain to an app also carries `port` (the app's saved port) and `protocol` (`http`) when the app has a port. Nothing is probed, and other edge kinds carry neither.

Scheduled tasks and pipelines also appear (nodes of kind `cron` and `pipeline`). Each has a `runs_for` edge to its app. A pipeline also gets a `runs_for` edge to every other app its deploy, promote, rollback, notify and run-job steps name, when you can read that app:

| Node | Fact | Meaning |
| --- | --- | --- |
| Cron | `schedule`, `next_run_at` | The stored cron expression and the next time it fires (omitted when the task is disabled) |
| Cron | `last_result`, `last_run_at` | The status and time of the last run |
| Pipeline | `last_result`, `branch`, `last_run_at` | The status, ref and finish time of the latest run |

Which pipelines appear:

| Scope | Shown when |
| --- | --- |
| App | You can read its app |
| Project | On a project's topology, pipelines of that project. On the whole-install topology, only when at least one app it targets is readable by you |
| Instance | Root callers only. On a project's topology, only when it targets an app in that project |

At most `LEVELRAIL_TOPOLOGY_JOB_NODE_MAX` (default 200) cron and pipeline nodes are returned per request; pipelines are taken in ID order, so the cut is stable. A node carries only the pipeline name and last run state, never its definition, steps, env or secrets. Last runs are read for all shown pipelines in one query. Alert rules are not graph nodes, so no alert edge is drawn; a pipeline's alert trigger is visible on the pipeline itself.

A fact is left out when nothing is stored for it, never guessed. Only domains and certificates you can read appear.

The projects list (`GET /api/v1/projects`) also returns a `summary` per project: `environments` (names), `last_deploy_at` (latest deploy across its apps) and up to three `stack` kinds (app kinds or database engines), limited to the apps and databases you can read. `LEVELRAIL_PROJECT_SUMMARY_STACK_MAX` changes the cap of three.

[Network shares](/network-shares) (`/api/v1/network-shares`) are left off this diagram: nothing in a project's stored configuration links a share to an app, so an edge would be a guess.

## Tunnel, firewall and external nodes

- `tunnel`: shown only to root callers when the Cloudflare tunnel is enabled and the project has domains. Facts: `state` and `link_count` (domains it fronts). Edge `tunnel_for` to each domain.
- App nodes carry fact `image`: the last repository segment of the image reference (no registry, credentials, tag or digest), used for the logo.
- `firewall`: shown only to root callers when host or edge rules are stored. Facts: `rule_count` and `open_ports` (distinct allowed host ports, capped). Edge `filters` to the ingress node.
- `external`: the host of a URL found in the env of an app you can read. Only the hostname is kept, never userinfo, port, path or query. Hosts the project owns and single-label or local names are skipped. Edge `env_reference` from the app.

For other callers the tunnel and firewall nodes are absent, with no placeholder or count. Caps: `LEVELRAIL_TOPOLOGY_EXTERNAL_MAX`, `LEVELRAIL_TOPOLOGY_ENV_SCAN_MAX`, `LEVELRAIL_TOPOLOGY_FIREWALL_PORT_MAX`.

## CLI and API

```bash
levelrail-cli apps projects topology <project-id>
```

This prints the graph as nodes and edges (kinds `app`, `database`, `volume`, `domain`, `load_balancer`, `node`, `ingress`, `cron`, `pipeline`; edge kinds `database_binding`, `depends_on`, `volume_attachment`, `egress_allow`, `routing`, `load_balances`, `placed_on`, `runs_for`); add `--json` for the raw response, the same JSON the canvas draws. The API is `GET /api/v1/projects/{id}/topology` (`read` ability). Whole-mesh data comes from `levelrail-cli nodes topology`, covered on [Network topology](/network-topology).

For a text diagram, run `lrail apps projects topology <id>|--all --format mermaid|dot`.

## Multi-service apps

A multi-service app (created from a `compose:` build or `POST /apps/{name}/compose`) shows one box per member service, not one collapsed box for the whole app: `dependsOn` and database bindings are declared per service, so collapsing them would hide exactly the relationships this page exists to show.

## See also

- [Network topology](/network-topology) - the whole-mesh, node-grouped view with live mesh reachability
- [Projects and organizations](/projects-and-organizations) - what a project is and how apps/databases get filed under one
- [Connecting apps to databases](/connecting-apps-to-databases) - how a database binding is created in the first place
- [App spec reference](/app-spec-reference) - `dependsOn:`, `volumes:`, and `env: { from: ... }` syntax
- [API reference](/api-reference) - `GET /api/v1/projects/{id}/topology`'s full request/response shape

## Install wide graph and text export

`GET /api/v1/topology` returns the same graph for the whole install. Both topology routes include only the apps and databases you can read, and accept `?format=json`, `mermaid` or `dot`.
