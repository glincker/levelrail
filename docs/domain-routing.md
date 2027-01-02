---
title: "How domain routing and failover work"
sidebarTitle: "Routing, failover and status"
description: "How requests reach your containers, client IPs behind a CDN, failover, raw TCP streams, routing status, the domain doctor and DNS provider connect."
"og:url": "https://docs.levelrail.com/domain-routing"
---

Use this page to check where requests go and why a domain does or does not answer. To check one domain now, run `levelrail-cli domains doctor <app> <domain>`.

## How domain routing actually works

When you deploy, the control plane builds a Caddy route that matches incoming requests by `Host` header and reverse-proxies them to the service's container. Static sites (`build.type: static`) skip the container and are served by Caddy from disk. Every request to a configured domain goes through this chain:

```mermaid
flowchart TD
  A["Request arrives<br/>with Host header"] --> B{"Maintenance<br/>mode on?"}
  B -->|Yes| C["Serve maintenance<br/>page"]
  B -->|No| D{"Redirect<br/>configured?"}
  D -->|Yes| E["Issue redirect<br/>301/302"]
  D -->|No| F{"WAF<br/>enabled?"}
  F -->|Yes, match| G{"Mode =<br/>detect?"}
  G -->|Yes| H["Log match,<br/>allow request"]
  G -->|No| I["Block request<br/>with 403"]
  F -->|No or skip| H
  I --> J["Request ends"]
  H --> K{"Rate limit<br/>exceeded?"}
  K -->|Yes| L["Return 429"]
  K -->|No| M["Proxy to<br/>backend<br/>container"]
  C --> J
  E --> J
  L --> J
  M --> J
```

### Managing DNS records from the dashboard

If you have connected Cloudflare DNS or Route53 DNS (see [Wildcard domains](/domain-certificates#wildcard-domains-dns-01-providers)), a domain's Domains tab also gets a **DNS records** panel: the A/AAAA/CNAME/TXT/MX/SRV/CAA records in that domain's zone, listed, added, edited and deleted without leaving the dashboard, each with a live resolved/pending/mismatch check against its configured value. It reuses the same provider credentials as wildcard ACME, so no separate API token is needed. NS and SOA records are read-only (provider-managed) and never appear.

<Note>
The zone shown is a best-effort guess, the domain's last two labels (`app.example.com` becomes `example.com`). That is wrong for multi-label public suffixes like `.co.uk`; the panel always echoes the exact zone it queried.
</Note>

The CLI covers add, list and remove. Editing a record in place is dashboard-only (it deletes the record and adds a new one).

```bash
levelrail-cli domains dns list <app> <domain>
levelrail-cli domains dns add <app> <domain> --type A --name www --value 203.0.113.10
levelrail-cli domains dns remove <app> <domain> --type A --name www --value 203.0.113.10
```

### One app, one domain set per environment

An app can carry a separate set of domains for each environment, so you do not duplicate the app for dev, UAT and production. The app routes the set of the environment it is tagged with. An environment without its own set falls back to the app's default domains, so existing apps keep working unchanged.

```bash
levelrail-cli apps domains add --env dev <app> dev.example.com
levelrail-cli apps domains add --env uat <app> uat.example.com
levelrail-cli apps domains list --env all <app>
```

`--env` takes an environment id, name or kind. In the dashboard, the Domains tab shows one tab per environment, with the active one marked. Moving the app to another environment switches the routed set on the next reconcile. A hostname still belongs to exactly one app across all sets.

Cloning an environment can copy every app's domain sets under rewritten hostnames, since a hostname cannot be shared:

```bash
levelrail-cli apps environments clone <id> --new-name uat \
  --copy-domains --domain-find example.com --domain-replace uat.example.com
```

Use `--domain-prefix uat.` instead to prepend a label to every copied hostname.

## Reachable links, health summary and the domain doctor

### Domain doctor

When a domain does not work, start here. `POST /api/v1/apps/{name}/domains/{domain}/doctor` (`read` ability) runs ordered checks and returns one fix per problem:

```bash
levelrail-cli domains doctor shop shop.example.com          # prioritised fix list
levelrail-cli domains doctor shop shop.example.com --json
```

Need the fix applied or the exact record? See [Diagnose a domain](/domain-diagnosis).

Each check has a `state` (`pass`, `warn`, `fail`, `skipped`, `unavailable`), a `tier` (1 blocks traffic, 2 blocks the certificate, 3 breaks soon, 4 hygiene) and, when it is not passing, a `fix` with a summary and at most one action (`request` with the API call, `link`, or `copy` with the exact record).

<Accordion title="Every check the doctor runs">

| Check | What it looks at |
| --- | --- |
| `dns.resolves` | what this server and public resolvers answer, and whether they disagree (propagating) |
| `dns.points_here` | whether the answers include this server's public address |
| `dns.aaaa_mismatch` | AAAA records that send IPv6 visitors somewhere else |
| `dns.cname_apex` | a CNAME at the zone apex |
| `caa.blocks_issuer` | CAA records that do not allow `letsencrypt.org` |
| `app.running` | the app is running and ready |
| `domain.held_back` | an import staged the domain without routing it |
| `proxy.ports` | another container (Traefik, nginx, Caddy) publishing port 80 or 443 |
| `net.port80` | port 80 answers (Let's Encrypt validates over it) |
| `tls.certificate` | the certificate served on 443 for this name: issuer, expiry, name mismatch, and a proxy's default certificate such as `TRAEFIK DEFAULT CERT` or Caddy's local authority |
| `http.status` | what `GET /` returns over HTTPS |
| `redirect.chain` | redirect loops, HTTP not redirecting to HTTPS, www and apex hops |
| `hsts.risk` | an untrusted certificate behind HSTS (a header from the site, or a preloaded TLD such as `.dev`), which browsers refuse with `net::ERR_CERT_AUTHORITY_INVALID` and no way to click through |
| `cert.renewal` | the stored certificate, stalled renewal, or the CA's last error with its next action |

Example response:

```json
{
  "domain": "shop.example.com",
  "app": "shop",
  "checked_at": "2026-10-10T12:00:00Z",
  "status": "problems",
  "probed": true,
  "checks": [
    {"id": "tls.certificate", "title": "A default certificate from Traefik is served", "state": "fail", "tier": 2,
     "detail": "subject \"CN=TRAEFIK DEFAULT CERT\" ...",
     "fix": {"summary": "Give that proxy a route and certificate for this domain ...",
             "action": {"kind": "request", "label": "Show proxy setup", "api": "GET /api/v1/system/reverse-proxy?domain=shop.example.com"}}}
  ]
}
```

</Accordion>

The doctor only connects to the domain when it resolves to this server's own public address (`APP_PUBLIC_HOST` or the detected public IPs, never the request's Host header), and it always dials that address, never an address taken from DNS. When the domain points elsewhere it runs the DNS checks only, sets `probed` to false and explains why in `probe_note`. The whole run is bounded by `APP_DOMAIN_DOCTOR_TIMEOUT` (default `20s`) and each probe by `APP_DOMAIN_DOCTOR_PROBE_TIMEOUT` (default `4s`).

<Note>
Probes run from this server, so a NAT that does not hairpin can make a port check warn even when visitors connect fine.
</Note>

### `reachable_url`: the link that actually works

`GET /api/v1/domains` returns `reachable_url` on every row, and `GET /api/v1/apps/{name}/environment-domains` returns a `reachability` map keyed by domain. The URL is `https://<domain>`, with the public HTTPS port only when one is configured (or 443 when TLS is terminated by a proxy in front). It is present only when the app is running and the domain is routable. Otherwise the field is omitted and `reachable_reason` says why:

| Reason | Meaning |
| --- | --- |
| `held_back` | an app import staged the domain without routing it yet |
| `stopped` | the app is stopped or has never run |
| `not_routed` | no standard public link exists: the ingress listens on a non standard port and no public HTTPS port is set, or the domain is not in the app's active environment |
| `not_resolving` | the last DNS check found no record, or a record pointing elsewhere (not counted when your own proxy fronts this server) |

The dashboard builds its **Open site** button from this field only, so it never shows a `:8443` or sslip.io link that does not answer. `levelrail-cli domains list` prints it in the `URL` column.

### Health summary

`GET /api/v1/traffic/summary` (`read` ability) feeds the sidebar badge and the health strip. `levelrail-cli domains summary` prints the same counts. It never does network I/O: it reads stored state and the last DNS check result for each domain, and is cached for `APP_TRAFFIC_SUMMARY_CACHE_TTL` (default `5s`).

- Domains are counted as `live`, `propagating`, `waiting`, `needs_attention`, `not_set_up`, `paused` or `unknown` (a domain never checked since the control plane started is `unknown`).
- Certificates are counted when expiring within `APP_TRAFFIC_CERT_EXPIRY_DAYS` days (default 30), expired, or failing to renew.
- `routes_with_errors` counts domains this server's ingress cannot reach (the **Unreachable** rows on the Traffic page).
- `zones_not_delegated` counts zones whose nameservers point elsewhere, from the last DNS zones listing within the [runtime setting](/runtime-settings) `traffic.zone_state_ttl` (default `24h`, seeded by `APP_TRAFFIC_ZONE_STATE_TTL`). Until zones have been listed it appears in `unavailable`.

<Accordion title="Example response">

```json
{
  "generated_at": "2026-10-10T12:00:00Z",
  "domains": {"total": 6, "live": 3, "waiting": 1, "propagating": 1, "needs_attention": 1, "not_set_up": 0, "paused": 0, "unknown": 0},
  "certificates": {"window_days": 30, "expiring": 1, "expired": 0, "renewal_failing": 1},
  "domains_not_resolving": 1,
  "attention": 1,
  "zones_not_delegated": 0,
  "routes_with_errors": 0
}
```

</Accordion>

### Activity

`GET /api/v1/domains/{domain}/activity` (`read` ability, limited to domains whose app you can see) returns the domain's recent changes from the audit log plus certificate issuance, renewals and the CA's last failure, newest first, as `{events: [{id, at, kind, title, detail, failed, action, actor: {type, name}, object: {type, id, href}}], next_cursor}`. Pass `next_cursor` back as `?before=` for the next page; `?limit=` and `?actions=` work as on the audit log. `levelrail-cli domains activity <domain>` prints it.

## Traffic: routing status for every domain at a glance

**Infrastructure > Traffic** in the dashboard (`GET /api/v1/network/proxy`, `read` ability) is a flat, one-row-per-domain table: which app a domain routes to, which node that app actually runs on, whether this control plane's own embedded ingress can reach it, its port, and TLS status and issuer.

It exists to catch one failure that is otherwise invisible. The embedded Caddy ingress reaches an app on another node only over the WireGuard mesh. If that path is down, the app's container can be perfectly healthy while its domain silently never routes. When the path is healthy the domain shows **Reachable**. See [Multi-node: Routing to apps on remote nodes](/node-mesh#routing-to-apps-on-remote-nodes) for how the mesh bind works.

A domain in the broken state shows an **Unreachable** badge with the reason (with a banner at the top of the page when any exist; `levelrail-cli nodes traffic` prints the same reason). Each unreachable row carries a **Move** button straight to the move-with-volumes flow described in [Moving an app with its volumes](/node-placement-and-moves#moving-an-app-with-its-volumes), or run the fix directly:

```bash
levelrail-cli apps set-node <app-name> <this control plane's own node id>
# or, to let auto-placement choose again:
levelrail-cli apps clear-node <app-name>
```

## Suggested hostnames

With a DNS zone connected, the add domain dialogs suggest a free name under it, built from the app name (`shop`, then `shop-2` and so on). Choose **Use** to take it.

## Rename an app's domain

```sh
levelrail-cli domains rename web old.example.com new.example.com --dry-run
levelrail-cli domains rename web old.example.com new.example.com
```

On the dashboard, use **Rename** on the domain's row.

The command shows its plan and asks before it changes anything (`--yes` skips the question). It reads what the old name answers, adds the new name, waits until it serves over HTTPS, replaces the old host name in the app's variables, restarts the app, waits until it is healthy, and then redirects the old name with a `308` that keeps the path. `--keep-old` leaves the old name serving instead, and `--timeout` bounds each wait.

Uptime monitors that check the old name are listed in the plan (and in `--json` under `monitors`). Once the rename has worked they are repointed to the new name, keeping the port, path and query. `--keep-monitors` leaves them alone, and so does a monitor that only accepts `3xx` codes, because it watches the redirect. A rename that fails leaves every monitor unchanged. A monitor that cannot be updated does not undo the rename: the command prints the `monitors update` command that fixes it and exits with a failed check. A monitor with custom headers needs them sent again, so replace each `VALUE` in that command.

It stops before changing anything when:

- the old name has basic auth, a login gate, firewall or rate limit rules, country rules, a traffic shield, path forwarding, maintenance mode, or a policy the command does not know, and the new name is not proven to have the same. Basic auth passwords cannot be compared, so move basic auth by hand.
- the old name's reach mode is anything other than direct, DNS-01 or undetermined, and the new name does not have the same mode. A tailnet name cannot be checked over the public internet, so the command always stops for it. For tunnel names, add the new name, set tunnel mode on it, and use `--allow-proxied`.
- the old name answers `401`, `403` or a redirect to another host. That is what an access proxy in front of the name looks like, for example Cloudflare Access. Protect the new name the same way and add it first. The command goes on only when both names answer the same.
- the old name's answer cannot be read, or a setting cannot be read.
- saved changes are waiting for a restart, including ones an interrupted rename left. Apply them or change them back first.
- the domain belongs to an environment domain set or a compose service.

It stops after adding the new name, and before it touches variables, when the new name does not serve in time or resolves to a proxy such as Cloudflare. Behind a proxy the command cannot see which server the name reaches. Check that the proxy sends the new name to this server, then run it again with `--allow-proxied`. After such a stop the new name stays attached and open, and the message has the command that removes it.

It sets no redirect when the new name redirects back to the old one, or answers differently from what the old name answered before. An access rule in the proxy that lets this server or your computer through cannot be seen this way, so check rules at the proxy yourself.

If the save, the restart or the health check fails, the command saves the old values again, except for a variable somebody else changed meanwhile. It restarts the app only when the new values may already be live and no other saved change would go live with them. It says what it did, and does not wait for the app to be healthy on the old values, so check that yourself. An app that has no record of the variables it runs with also stops here: redeploy it once, then run the command again.

Only whole host names are replaced, and email addresses are left alone. Masked and secret variables are listed as not checked. Build-time variables need a new build. Change callback addresses at login providers, webhooks at other services and an `app.yaml` that names the old domain yourself.

## Domains without an app

A domain does not have to belong to an app. A [standalone domain](/standalone-domains) proxies to a port on this server, an address on your network, an external URL, another app's port or a container, and gets every per-domain feature on this page. In the dashboard, **Add domain** offers **Proxy to a port or URL** next to **Route to an app**; from the CLI:

```bash
levelrail-cli domains standalone add <domain> --target 127.0.0.1:3000 --confirm
```

The same page explains the **Server address** card, which shows the public IPv4 and IPv6 your DNS records must point at, with a manual override.

## Unmatched hosts and the bare server address

A request for a host no app or standalone domain claims, including the server's bare IP, gets the help page by default. Two runtime settings change that:

- `ingress.unmatched_mode`: `diagnostic` (default) shows the help page, `not_found` answers a plain 404 with no detail, `redirect` sends the visitor to `ingress.unmatched_redirect_url`.
- `ingress.unmatched_redirect_url`: an absolute http or https URL. With `redirect` mode and no URL, the help page stays.

```bash
levelrail-cli settings runtime set ingress.unmatched_mode not_found
```

## Edge limits, client IPs and failover

Every proxied domain gets the same edge policy, on by default. All of it is tuned by environment variables on the control plane (set them in the systemd unit or compose file); `APP_INGRESS_HARDENING=false` restores the bare Caddy config. `levelrail-cli doctor` shows the active policy in its `ingress_edge` check.

| Variable | Default | What it does |
| --- | --- | --- |
| `APP_INGRESS_READ_HEADER_TIMEOUT` | `10s` | Time a client gets to send its request headers. This is the slowloris limit. |
| `APP_INGRESS_READ_TIMEOUT` / `APP_INGRESS_WRITE_TIMEOUT` | `0` (off) | Whole-request deadlines. Left off so uploads, downloads and SSE streams keep working. |
| `APP_INGRESS_IDLE_TIMEOUT` | `2m` | Idle keep-alive connections are closed after this. |
| `APP_INGRESS_MAX_HEADER_BYTES` | `131072` | Largest request header block. |
| `APP_INGRESS_MAX_BODY_BYTES` | `1073741824` | Largest request body (1 GiB), answered with `413`. `0` removes the cap. |
| `APP_INGRESS_PROTOCOLS` | `h1,h2,h3` | HTTP/1.1, HTTP/2 and HTTP/3. HTTP/3 needs `443/udp` open. |
| `APP_INGRESS_RETRY_WINDOW` | `2s` | How long a request is retried when its upstream refuses connections, before the friendly 503. |
| `APP_INGRESS_DIAL_TIMEOUT` | `2s` | Time allowed to connect to a container. |
| `APP_INGRESS_PASSIVE_FAIL_DURATION` | `5s` | A replica that fails a connection is skipped for this long (pools of two or more replicas only). |
| `APP_INGRESS_UNAVAILABLE_RETRY_AFTER` | `5` | Seconds in the `Retry-After` header of the friendly 503. |
| `APP_INGRESS_GRACE_PERIOD` | `0` (`3s` with socket activation) | How long open requests get to finish when the config is reloaded or the process stops. `0` waits without limit. With HTTP/3 on, a value above `0` also cuts open HTTP/3 streams after each reload. |
| `APP_INGRESS_STREAM_CLOSE_DELAY` | `24h` | How long WebSockets and other upgraded connections stay open after the ingress config reloads. The config reloads whenever any app is published or its route changes, and Caddy closes upgraded connections at once unless this is set. `0` restores that. A per-domain stream close delay in tuning wins for that domain. |
| `APP_INGRESS_RELOAD_DRAIN` | `1s` | How long a config reload may hold new connections while just accepted ones send their request, so none is dropped without a response. `0` turns this off. |
| `APP_INGRESS_HOLD_WINDOW` | `10m` | How long a previously routed domain keeps its route and certificate while its app has no ready container (see [When a backend is down](#when-a-backend-is-down)). |

A config reload (a new domain, a deploy cutover) does not cut open WebSockets, server-sent events or slow responses. Idle keep-alive connections are closed and clients reconnect. A stream still ends when the container serving it stops.

Request limits and the trusted proxy list can also be changed without a restart: Domains, Platform settings, "Request limits and trusted proxies" in the dashboard, `levelrail-cli settings edge get|set|fix`, or `GET`/`PUT /api/v1/settings/ingress/edge` (changing needs root). A saved value applies on the next reconcile and an environment variable above, when set, wins and shows as locked. Trusting another proxy asks for confirmation (`--confirm-weakening`, or `confirm_weakening` in the API), and once `ingress.trusted_proxies` is saved in the runtime settings the list can only be changed there. Header size, the header read timeout and the idle timeout belong to the shared HTTP server, so they are instance wide. The request body cap can also be set per app: the Request size cap card on the app's Domains tab, `levelrail-cli ingress-limits show|set|clear APP`, or `GET`/`PUT /api/v1/apps/{name}/ingress-limits`. An app cap replaces the instance cap for that app's domains.

The same command and route set how the ingress reaches an app. `--protocol h2c` (`upstream_protocol`, or `upstreamProtocol: h2c` in app.yaml) speaks cleartext HTTP/2 to the replicas, which gRPC servers without TLS need; websocket upgrades do not work over it. `--max-in-flight N` (`max_in_flight`, or `maxInFlight`) caps requests in flight on each replica. When every replica is at its cap the ingress answers 503 at once.

Per-app monthly spend caps (warn at 50, 80 and 100 percent by default, with throttle or pause only when you opt in per app) are described in [Spend caps](/spend-caps); the cap card sits on the app's Deploys tab.

### Concurrent requests and body read time

Two runtime settings guard the edge for routes that are not websockets or event streams. A saved change re-renders the ingress config at once, with no restart.

| Setting | Default | Range | What it does |
| --- | --- | --- | --- |
| `ingress.max_requests_per_ip` | `256` | 8 to 100000 | Most requests one client address may have in flight at once. A request over the limit gets `429` with `Retry-After: 1`. Websockets and event streams are not counted. |
| `ingress.body_read_timeout_seconds` | `1800` | 60 to 86400 | Seconds a request body may take to arrive. Raise it for very slow or very large uploads, lower it to drop stalled clients sooner. |

Change them in Settings, Runtime settings, Networking card, or with `levelrail-cli settings runtime get|set ingress.max_requests_per_ip`. Environment variables (`APP_INGRESS_MAX_REQUESTS_PER_IP`, `APP_INGRESS_BODY_READ_TIMEOUT_SECONDS`) seed the defaults. The count is per client address as the edge sees it, so behind a CDN or proxy set the trusted proxy list (below) first, or every visitor shares one address.

```bash
levelrail-cli settings runtime set ingress.max_requests_per_ip 512
```

The API server has its own limit on the request header block: `api.max_header_bytes` (default `65536`, 8192 to 1048576, Settings, Runtime settings, Networking card). The server reads it at start, so a change needs a restart. It is separate from `APP_INGRESS_MAX_HEADER_BYTES`, which applies to app traffic at the edge.

For an address-based rate limit by route or path, use the [WAF rate limit](/domain-edge-controls#opt-in-waf-and-rate-limiting).

### Real client IPs behind a CDN or proxy

By default the app sees the address that connected to Levelrail, and any `X-Forwarded-For` the client sent is discarded (so it cannot be spoofed). If Levelrail itself sits behind Cloudflare, a load balancer or another proxy, tell it which peers to trust:

```bash
APP_INGRESS_TRUSTED_PROXIES=203.0.113.0/24,private_ranges
APP_INGRESS_CLIENT_IP_HEADERS=CF-Connecting-IP   # optional, defaults to X-Forwarded-For
```

The edge and the API use one trusted proxy list: the value the edge applies (environment, dashboard value or the Cloudflare preset) is the list the API trusts when it reads a client address, so the two cannot disagree. `levelrail-cli doctor` warns with `ingress_trusted_bridge` when that list includes a range covering Docker bridge networks (`172.16.0.0/12`) while the dashboard listens on all interfaces, because containers on those networks would then count as proxies. Trust only the real proxy addresses, or bind the dashboard to `127.0.0.1` with `APP_HTTP_ADDR`.

`private_ranges` expands to the RFC 1918 and loopback ranges. For a trusted peer, the client address is read from the header (right to left for `X-Forwarded-For`, so a forged left-most entry is ignored), appended to `X-Forwarded-For`, and sent to the app as `X-Real-IP`. Every app receives `X-Real-IP`, trusted proxy or not.

<Warning>
Keep the trusted list to the proxies you actually run: anything listed can claim any client address.
</Warning>

For Cloudflare, switch on the Cloudflare client IP preset (`levelrail-cli settings ingress cloudflare set --preset cloudflare --confirm-weakening`) instead of pasting ranges; see [Run behind Cloudflare](/behind-cloudflare) for the full setup and what the proxy leaves exposed.

### Running behind a TLS proxy

If the proxy is Traefik (Coolify's included), `levelrail-cli proxy setup` turns this mode on and writes one route per domain into Traefik's watched directory, kept in step with every domain you add or remove. See [Run behind an existing proxy](/behind-an-existing-proxy#one-step-setup-traefik-including-coolify). The domain check then says the proxy handles certificates instead of asking for ports 80 and 443 on this server.

If Traefik, nginx or Caddy owns 80 and 443 and forwards to this ingress, set the **Public HTTPS port** (`public_https_port`, usually `443`) so generated links omit the ingress listen port, and turn on `tls_terminated_upstream` when the proxy also holds the certificates so this instance never runs ACME. Details and a Traefik example: [Run behind an existing proxy](/behind-an-existing-proxy#several-instances-behind-one-proxy). An ACME failure notice for non-standard ingress ports does not apply in this mode, because the proxy handles HTTPS.

### When a backend is down

A request that cannot reach its container is retried for `APP_INGRESS_RETRY_WINDOW`. With two or more replicas a refused connection moves to another replica at once and the failed one is skipped for `APP_INGRESS_PASSIVE_FAIL_DURATION`, so a killed replica costs no requests. A single-replica app, or a pool with no live replica, answers a styled `503` with `Retry-After` and a page that reloads itself, not Caddy's bare `502`. A [custom error page](/domain-edge-controls#custom-error-pages) for the domain replaces it.

A domain whose app was routed in the last `APP_INGRESS_HOLD_WINDOW` (default `10m`) but has no ready container right now (a `recreate` deploy, a crash, a restart) keeps its route and its certificate and answers the same `503` instead of a TLS error or a dead connection. A domain that has never been routed since the control plane started is not held, so adding a domain before the first deploy does not start certificate issuance early. With `ingress.diagnostic_show_state` on, the held page says why: a stopped app answers `503` with "This app is stopped." and no auto-refresh or `Retry-After`; a deploy in progress or an unhealthy app keeps the self-refreshing page and `Retry-After`. With it off, every held host shows the same generic wording and nothing about its state.

### Surviving a control plane restart

The embedded Caddy lives in the control plane process, so a restart would close ports 80 and 443 for its length. New installs close that gap by default: systemd owns the listening sockets.

```bash
./install.sh                                          # new install, socket activation on
LEVELRAIL_SOCKET_ACTIVATION=0 ./install.sh            # new install, opt out
LEVELRAIL_SOCKET_ACTIVATION=1 ./install.sh upgrade    # switch an existing install (one short stop)
LEVELRAIL_SOCKET_ACTIVATION=0 ./install.sh upgrade    # switch back
```

An `upgrade` with the variable unset keeps whichever mode the install is already in. Docker Compose deployments are unchanged: they do not use systemd and bind the ports themselves.

The installer writes `levelrail-http.socket` and `levelrail-https.socket`. The control plane detects the inherited sockets (`LISTEN_FDS`, named `http` and `https`) on its own; no extra setting is needed. While the process is down the kernel queues new connections, and the new process serves them when it is up, so visitors see a slower response instead of a refused connection. Measured numbers are on the [resilience](/resilience#ingress-availability-windows-measured) page, and the decision is in [ADR 025](https://github.com/glincker/levelrail/blob/main/adr/025-ingress-restart-gap-socket-activation.md).

The control plane also saves its last applied route table, sealed with a key derived from the master key, and serves it as soon as it starts, before its first reconcile pass. `levelrail-cli doctor` reports `ingress_survives_control_plane` with the next step when this is not true on your install. Details and limits: [resilience](/resilience#what-happens-to-traffic-when-the-control-plane-restarts).

The in-process hop marker changes on every start. A restored snapshot has the new marker swapped in before it loads, so HTTPS sign-in through the dashboard host works before the first reconcile.

<Accordion title="Socket activation trade-offs">

- HTTP/3 and ACME HTTP-01 are not available in this mode (TLS-ALPN-01 on 443 and DNS-01 still issue certificates).
- The sockets stay open while the service is stopped on purpose.

</Accordion>

## Raw TCP streams: forwarding a non-HTTP port

Domains, WAF, redirects and error pages are all for HTTP(S). Some services are not HTTP: a Postgres instance, an SSH server, a game server. A **stream** forwards a host port to one of an app's container ports byte for byte, with no Host-header routing and no protocol awareness.

```bash
levelrail-cli apps streams create my-postgres --host-port 15432 --container-port 5432
levelrail-cli apps streams list my-postgres
levelrail-cli apps streams delete my-postgres <id>
```

The dashboard's app **Streams** tab lists, adds and removes forwards, and the API is `GET`/`POST /api/v1/apps/{name}/streams` and `DELETE /api/v1/apps/{name}/streams/{id}`.

Streams use the same embedded Caddy through its [`layer4`](https://github.com/mholt/caddy-l4) app, not a second proxy.

<Warning>
Creating or deleting a stream restarts the app automatically, because Docker cannot add a published port to a running container.
</Warning>

Scope: TCP only, one stream per forward, no access lists, and no TLS termination on the stream (if the backend speaks TLS, that is between the client and the backend). Multi-app and load-balanced streams are not supported.

## Connect with your DNS provider (Domain Connect)

This is optional and opt-in, and it is off by default. When the `domainconnect.enabled` setting is on, the domain page can offer a Connect button for DNS providers that support Domain Connect. You approve the record on your provider's own page and Levelrail never sees a token.

Pressing the button sends the domain, this server's public IP and the dashboard return URL to levelrail.com, which signs the request. Nothing is sent until you press it, and the pasted token path and manual records stay available.

```bash
levelrail-cli domains connect app.example.com
levelrail-cli domains connect preview.example.com --preview
```

The command prints the approval link, opens it unless you pass `--no-open`, then waits until the DNS check passes. If a record already exists at the name, it lists what would be replaced and asks for `--confirm`. The provider's redirect is only a hint: success is the DNS check passing. Only the root account can use it. Status: experimental, not yet proven on a real provider.

## Next steps

<CardGroup cols={2}>
  <Card title="Add a domain and HTTPS" href="/domains-and-ingress">
    Point DNS at your server and go live.
  </Card>
  <Card title="Certificates and wildcards" href="/domain-certificates">
    Trusted certificates, your own certificate, HSTS and wildcards.
  </Card>
  <Card title="Protect and shape traffic" href="/domain-edge-controls">
    WAF, rate limits, maintenance mode, redirects and sign-in.
  </Card>
</CardGroup>
