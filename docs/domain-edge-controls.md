---
title: "Domain controls: WAF, redirects and auth"
sidebarTitle: "Protect and shape traffic"
description: "Per-domain WAF and rate limiting, maintenance mode, redirects, custom error pages, search engine hiding, auth gate, request limits and proxy tuning."
"og:url": "https://docs.levelrail.com/domain-edge-controls"
---

Each control here is set per domain, mostly from the app's **Domains** tab. Pick the one you need.

## Opt-in WAF and rate limiting

Both are Caddy modules registered at build time, not separate containers. They are off by default and configured per domain.

- WAF: OWASP Coraza with the stock OWASP Core Rule Set (`github.com/corazawaf/coraza-caddy/v2`)
- Rate limiting: Caddy's `rate_limit` module (`github.com/mholt/caddy-ratelimit`)

### Excluding rules

A rule that matches your app's normal traffic can be turned off for one domain by its CRS id, shown in the ingress logs. Use `domains waf set APP DOMAIN --exclude-rules 942100,920350` or `excluded_rule_ids` on the domain's `waf` route. The list is replaced as a whole; an empty one removes all exclusions, and leaving it out keeps what is saved. Up to 100 ids.

### WAF modes: detect or block

| Mode | Behavior | Default | Use case |
| --- | --- | --- | --- |
| `detect` | Logs OWASP CRS matches but never rejects | Yes, new domains | Monitor for false positives first |
| `block` | Actually rejects requests matching CRS rules | No | Deploy after validating detect logs |

<Warning>
The OWASP CRS can produce false positives against normal app traffic. Enable WAF in `detect` mode first, watch logs for a while, then switch to `block` once you are confident it is not flagging legitimate traffic. There is no auto-promote from detect to block; you flip it yourself.
</Warning>

### Rate limiting parameters

Rate limiting is independent of WAF and configured per client IP with two numbers:

| Parameter | What it does | Example |
| --- | --- | --- |
| `requests/sec` | Sustained cap, averaged over 10 seconds | 20 |
| `burst` | 1-second window allowance above sustained rate | 50 |

Clients exceeding either limit get a 429 response. Set burst equal to or below requests/sec for a strict, non-bursting cap.

### Configuration

<Tabs>
<Tab title="Dashboard">

Each domain's row in an app's **Domains** tab has an **Add WAF / rate limit** control.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli domains waf get|set|clear <app> <domain>
levelrail-cli domains waf set my-app my-app.example.com --waf --mode detect --rps 20 --burst 50
```

</Tab>
<Tab title="API">

```text
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/waf
```

</Tab>
</Tabs>

<Accordion title="Not included in v1">

- No UI for custom CRS exclusion or override rules.
- No per-path or per-route rate-limit scoping (whole-domain only).
- No separate WAF/rate-limit event log (use Caddy's access log).

</Accordion>

## Maintenance mode

While a domain is in maintenance, the ingress answers `503` with a small page instead of proxying to the app. The container keeps running.

| Setting | Meaning |
| --- | --- |
| `title`, `message` | Page text, plain text only (HTML is shown as written), up to 120 and 2000 characters. Empty uses the default page. The page follows the visitor's light or dark preference. |
| `retry_after_seconds` | Sent as `Retry-After`, 1 to 86400. Default 300. |
| `until` | RFC 3339 end time. Creates a linked [scheduled maintenance](/scheduled-maintenance) window (app scope, no deploy freeze), so the dashboard banner and the public status page show it. When the window ends, or is cancelled, maintenance ends on its own within a minute and an audit entry `domain_maintenance.ended` is written. |
| `bypass` | Up to 32 IP addresses or CIDRs whose clients still reach the app, for example your office, so you can check the site while it is down. Matched on the client address after trusted proxy headers. `0.0.0.0/0` is refused. |
| `max_duration_seconds` | Safety net for maintenance with no `until`: it switches itself off after this long. Omitted takes `APP_MAINTENANCE_MAX_DURATION` (default none), `0` means no limit, at most 30 days. Ignored when `until` is set, since the window already ends it. |
| `bypass_health_check` | Default on. When the app has an HTTP readiness path, requests to exactly that path still reach the app, so uptime probes are not answered with `503`. A readiness path of `/` is never bypassed, because that is the homepage itself. |

Bypassed requests go through the domain's normal route, so basic auth, the auth gate and the WAF still apply to them. When the app has no running container, every request gets the page.

The page is self-contained (inline CSS, no files from your app) and carries `Cache-Control: no-store`. Requests for assets (`/_next/*`, `/static/*`, `/assets/*`, and files such as `.css`, `.js`, images and fonts) get an empty `503` with `Cache-Control: no-store` and a `text/plain` type instead of the page, so browsers and CDNs never store HTML under an asset URL. The brief "Updating" hold page shown during a deploy follows the same rule. After maintenance ends the next request reaches the app; nothing in the `503` is cacheable. A service worker that cached assets keeps serving them until it updates, which a normal reload does.

```bash
levelrail-cli domains maintenance set web app.example.com \
  --title "Upgrading the database" --message "Back in about 30 minutes." \
  --for 45m --retry-after 10m --bypass 203.0.113.7,10.0.0.0/8
levelrail-cli domains maintenance get web app.example.com
levelrail-cli domains maintenance clear web app.example.com   # also cancels the linked window
```

To put every domain of an app into maintenance at once, add `--app` and drop the domain: `levelrail-cli domains maintenance set --app web --for 2h`. It applies to all domains or none and reports the domain and stage that failed, with nothing changed. `GET`, `PUT` and `DELETE /api/v1/apps/{name}/maintenance` do the same over the API, and the app's pages show one app-level banner instead of one per domain. A deploy while an app is in maintenance completes and leaves maintenance on; the deploy sheet and the Deploy button say so.

The API is `PUT /api/v1/apps/{name}/domains/{domain}/maintenance` with an optional JSON body of the fields above; an empty body keeps the default page. Running `set` again replaces the settings. On the dashboard, open the app's **Domains** tab and choose **Page and schedule** next to the maintenance toggle.

Agents use the MCP tools `set_domain_maintenance`, `set_domain_redirect` and `set_domain_error_page`.

### What visitors get, and what it does not do

- Every URL of the domain answers `503` with the page and a `Retry-After` header. Scripts, styles, images and API calls are not served either, so nothing in the page can load from the app.
- The container is not stopped or restarted, and a deploy during maintenance does not end it: the setting is stored per domain and only you, `until` or the max duration clear it.
- Turning maintenance on creates a linked alert silence for the app's down, DNS, certificate and request error or latency alerts (threshold rules on request counts, 4xx and 5xx counts, upstream errors, latency and traffic volume only). It is listed under Alerts > Silences as "Created by maintenance", cannot be ended on its own, and is removed when maintenance ends, including an automatic end or an end that happened while the control plane was down. CPU, memory, disk, restart and crash alerts still fire, as does any threshold rule on a metric not classed as a request metric, because the app keeps running. A probe on the readiness path still reaches the app unless you turned that off.
- The audit log records who turned it on (`domain_maintenance.started`) and off (`domain_maintenance.ended`). Both rows carry a `detail` with `started_at`, `duration_seconds`, `actor` and, for the end, `end_reason`: `manual`, `until`, `max_duration` or `domain_removed` (the domain left its app). Automatic ends are written by the system actor.
- The public status page lists every maintenance. With an `until` it shows the dated window; without one it shows an entry marked **ongoing**, which is resolved (listed as completed) when maintenance ends.

### Not leaving it on

- Turning it on from the dashboard asks for confirmation: it lists the points above, the end time or max duration that applies, and a live preview of the page, rendered by the server with the same template visitors get.
- While any domain is in maintenance a banner on every page shows how long it has been on and when it ends, with a one click **End maintenance**. It cannot be dismissed.
- A domain that has been on longer than `APP_MAINTENANCE_ATTENTION_AFTER` (default `4h`) appears in the [attention center](/attention-center) as a warning. `0` or an unparseable value falls back to the default.
- `levelrail-cli domains maintenance status` lists every domain in maintenance across all apps, how long each has been on, whether its alerts are silenced and how the status page shows it. `levelrail-cli domains maintenance preview` prints the page and headers without enabling anything.

Worked example: take `app.example.com` down for a database upgrade, keep your office able to check it, and never leave it on past four hours.

```bash
levelrail-cli domains maintenance preview --title "Upgrading the database" --message "Back in about 30 minutes."
levelrail-cli domains maintenance set web app.example.com \
  --title "Upgrading the database" --message "Back in about 30 minutes." \
  --max-duration 4h --retry-after 10m --bypass 203.0.113.7
levelrail-cli domains maintenance status
# app.example.com  app=web  on for 12m  auto off 2026-11-01T06:00:00Z
levelrail-cli domains maintenance clear web app.example.com
```

The same data is available over the API: `GET /api/v1/maintenance/domains` (read) returns every active entry with `started_at`, `auto_off_at` and `elapsed_seconds`, and `POST /api/v1/maintenance/preview` (read, changes nothing) returns the page `html`, `status` and `retry_after` for a given `title`, `message` and `retry_after_seconds`.

Behind another reverse proxy, maintenance applies only when that proxy is proven to forward to the ingress; otherwise the dashboard shows it as **Saved, not enforced**. See [traffic controls behind a proxy](/behind-an-existing-proxy#traffic-controls-behind-a-proxy).

## Domain redirects

For force HTTPS, www and apex presets, aliases and other per-domain controls (headers, path forwarders, country rules, caching), see [Domain traffic controls](/domain-traffic-controls).

A redirect sends a domain to a different URL instead of proxying to a container, for example `www.example.com` to `example.com`, or `old-domain.com` to `https://newapp.example.com/promo` during a migration. It uses Caddy's `static_response` handler with a `Location` header, so there is no new container or infrastructure.

### Configuration

<Tabs>
<Tab title="Dashboard">

Each domain's row in an app's **Domains** tab has an **Add redirect** control.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli domains redirect get|set|clear <app> <domain>
levelrail-cli domains redirect set my-app www.example.com --target https://example.com
```

Add `--temporary` for a `302`, or `--status 307`/`--status 308`. The default is a permanent `301`. `--preset www-to-apex` or `--preset apex-to-www` sets up the www and apex pair instead of a fixed target. A redirect that would loop back to its own domain is refused.

</Tab>
<Tab title="API">

```text
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/redirect
```

</Tab>
</Tabs>

### Redirect status codes

| Code | Type | Use case |
| --- | --- | --- |
| `301` | Permanent (default) | Renames, www-to-apex normalization, or expected permanent moves |
| `302` | Temporary | Redirects you plan to undo (browsers and search engines don't cache these) |
| `307` | Temporary, keeps the method | Like 302, but a POST stays a POST |
| `308` | Permanent, keeps the method | Like 301, but a POST stays a POST |

### Requirements

- The domain must already be one of the app's domains. Add it first with `levelrail-cli apps domains add <app> www.example.com`.
- Target must be an absolute URL, such as `https://example.com`. Bare hostnames, relative paths, and non-HTTP(S) schemes are rejected.
- A target that is only an origin keeps the request path and query, so `www.example.com/pricing?plan=pro` goes to `https://example.com/pricing?plan=pro`. A target with its own path, query, or fragment always redirects to exactly that URL.

<Note>
If a domain has both a redirect and maintenance mode configured, maintenance mode wins and the domain serves the maintenance response. Clear maintenance mode to let a configured redirect take effect.
</Note>

## Custom error pages

Replace Caddy's bare default error text, or whatever the backend returned, with your own HTML for a domain. Four status codes are supported: `404`, `500`, `502` and `503`. The original status code is kept and only the body changes. It covers both a status the backend actually returns and a proxy failure such as an unreachable container, which Caddy turns into its own 502 or 504.

- A domain can have several mappings at once, for example a custom `404` and a separate `503` "temporarily down" page.
- The HTML is served byte for byte: no templating, no variables, and no per-app default separate from the per-domain mapping.

<Tabs>
<Tab title="Dashboard">

Each domain's row in an app's **Domains** tab has an **Add error page** control. Pick a status code and paste in HTML. There is no live preview.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli domains error-pages get|set|clear <app> <domain>
levelrail-cli domains error-pages set my-app my-app.example.com --code 404 --body-file 404.html
```

</Tab>
<Tab title="API">

```text
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/error-pages
```

`PUT` upserts one status code mapping per call. `DELETE` takes an optional `?status_code=` to remove one mapping, or removes all of the domain's mappings when omitted.

</Tab>
</Tabs>

## Hide a domain from search engines

Consoles, staging sites and internal tools should not show up in search results. Per domain, turn on **Hide from search engines** (domain editor), run `levelrail-cli domains search-visibility <app> <domain> --hide`, or `PUT /api/v1/apps/{name}/domains/{domain}/search-visibility` with `{"hidden": true}`. The ingress then:

- sends `X-Robots-Tag: noindex, nofollow, noarchive, nosnippet` on every response, overriding the app's own value;
- answers `/robots.txt` itself with a disallow-all file, even if the app serves its own.

<Note>
This is a request that well-behaved crawlers honour. It is not access control: use basic auth or an [auth gate](#auth-gate-forward-auth) to keep people out. It takes effect on the next ingress reconcile pass, and a crawler that already indexed the page drops it on its next visit. Domains are open to search engines by default.
</Note>

## Security header check

`levelrail-cli domains security-headers <app> <domain>` (or `GET /api/v1/apps/{name}/domains/{domain}/security-headers`) requests `https://<domain>/` and lists which of HSTS, Content-Security-Policy, X-Content-Type-Options, X-Frame-Options, Referrer-Policy and Permissions-Policy it sends. Each missing header comes with the `domains headers add` command that sets it. The check changes nothing and keeps no header values. A `frame-ancestors` policy counts as X-Frame-Options. Review a suggested value before you apply it: HSTS in particular is remembered by browsers. The request is given up after `APP_DOMAIN_DOCTOR_PROBE_TIMEOUT` (default 4 seconds), and a result is reused for `APP_DOMAIN_SECURITY_HEADERS_CACHE_TTL` (a duration, default 10 seconds).

## Public files: security.txt and app links

The ingress can serve these files on a domain, so the app needs no code for them:

| File | Served at |
| --- | --- |
| `security.txt` | `/.well-known/security.txt` and `/security.txt` |
| `apple-app-site-association` | `/.well-known/apple-app-site-association` and `/apple-app-site-association` |
| `assetlinks.json` | `/.well-known/assetlinks.json` |

The files are public, even when the domain has sign-in or maintenance on. In the dashboard, open the domain's **Public files** row. From the CLI:

```
levelrail-cli domains well-known get web app.example.com
levelrail-cli domains well-known set web app.example.com security.txt --contact security@example.com
levelrail-cli domains well-known set web app.example.com assetlinks.json --file ./assetlinks.json
levelrail-cli domains well-known clear web app.example.com security.txt
```

With `--contact` (repeatable, an email or https URL) the `security.txt` is written for you. It expires in 180 days unless you set `--expires-days` or `--expires`, and `--policy` adds a policy URL. An attention item appears before it expires (`LEVELRAIL_SECURITY_TXT_WARN_DAYS`, default 30 days). The largest accepted file is the `ingress.wellknown_max_bytes` [runtime setting](/runtime-settings) (default 131072 bytes).

API: `GET /api/v1/apps/{name}/domains/{domain}/well-known` needs `read`. `PUT` and `DELETE` on `.../well-known/{file}` need `write:sensitive`.

## Auth gate (forward auth)

An auth gate puts your own auth service (Authelia, oauth2-proxy, a small app of your own) in front of a domain. Before a request reaches your app, the ingress sends a `GET` to the auth service with the original request's `Cookie` and `Authorization` headers plus `X-Forwarded-Method`, `X-Forwarded-Uri`, `X-Forwarded-Host`, `X-Forwarded-Proto` and `X-Forwarded-For`. The request body is never sent.

- **2xx**: the request goes on to your app, carrying only the response headers you listed in **copy headers**.
- **Anything else**: the auth service's status, headers (including `Location` and `Set-Cookie`) and body go straight back to the visitor. A `302` to your login page is passed through as is.
- **Auth service down or too slow**: the visitor gets a `502` (unreachable) or `504` (timed out). The request never reaches your app.

The gate is off by default and runs after rate limiting, the WAF and basic auth, and before caching and the proxy to your app.

<Warning>
On every request to a gated domain, the ingress first deletes any copy of each copy header that the visitor sent. Your app only ever sees values that came from the auth service.
</Warning>

### Worked example

Your auth service answers `GET /check`. For a signed-in visitor it returns `200` with `X-User`, `X-Email` and `X-Name`; otherwise it returns `302` to its login page.

```bash
levelrail-cli domains auth-gate set my-app app.example.com \
  --url http://auth:9091 --check-path /check \
  --copy-header X-User,X-Email,X-Name
```

A visitor who sends `X-User: admin` themselves gets that header removed before the check. If the visitor is signed in, the app receives the auth service's `X-User`, `X-Email` and `X-Name`.

### Settings

| Setting | Default | Notes |
| --- | --- | --- |
| Auth URL | required | `http` or `https`, a host, no username or password, no query. Internal addresses are allowed. A base path is kept: `https://auth.example.com/api` plus `/check` calls `/api/check`. |
| Check path | `/` | Absolute path, may carry its own query. |
| Copy headers | none | Up to 16 header names. `Cookie`, `Authorization`, `Host` and the `X-Forwarded-*` headers cannot be copied. |
| Timeout | runtime setting `domains.auth_gate_timeout` (default `5s`, 1s to 1m) | Per domain override in seconds, which wins over the setting. `APP_AUTH_GATE_TIMEOUT` only seeds the setting and takes a Go duration (`3s`) or whole seconds. A changed setting applies at the next ingress refresh. |

<Tabs>
<Tab title="Dashboard">

Each domain's row in an app's **Domains** tab has an **Add an auth gate** control next to basic auth.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli domains auth-gate get|set|clear <app> <domain>
```

</Tab>
<Tab title="API">

```text
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/auth-gate
```

Writes need the root ability, like basic auth.

</Tab>
</Tabs>

### Built-in sign-in (SSO for apps)

Instead of running your own auth service, set the provider to **Levelrail sign-in** (`builtin`). Visitors sign in with their account on this installation, through the same sign-in page as the dashboard (passwords, passkeys, two-factor), and only the users, [teams and roles](/teams-and-roles) you allow get through. Your app receives `X-User` and `X-Email` (the email) and `X-Name` (the display name). Visitor-sent copies of those headers are always removed first.

It needs the platform primary domain (**Settings > Ingress**), because visitors are sent to the dashboard to sign in. Signing in there with an OAuth provider (Google, GitHub) ends on the dashboard; open the app link again and it goes straight through.

```bash
levelrail-cli domains auth-gate set my-app app.example.com \
  --provider builtin --allow alice@example.com --allow-team ops --allow-role support
levelrail-cli domains auth-gate log my-app app.example.com --since 24h
levelrail-cli domains auth-gate revoke my-app app.example.com
```

<Warning>
Nobody gets in by default. A built-in gate with no allow rule denies everyone, including admins.
</Warning>

A few behaviours to know:

- Denied users see a plain 403 page that names the account they are signed in with, never a redirect loop. Fetch and XHR requests (`Accept: application/json` or `X-Requested-With`) get a `401` JSON body with a `login_url` instead of a redirect.
- A guest, meaning a user whose role only sees granted environments, also needs a grant for the app's environment. Standalone domains have no environment, so they are closed to such users.
- Plain http apps cannot use the built-in provider unless `APP_GATE_ALLOW_HTTP=true`; the session cookie is then not `Secure`.

| Variable | Default | Effect |
|---|---|---|
| `APP_GATE_TOKEN_TTL` | `1m` | Sign-in tokens are single use, only work on the host they were issued for and only in the browser that started the sign-in. Only hashes are stored. |
| `APP_GATE_SESSION_TTL` | `12h` | Gate sessions end early when the user signs out of the dashboard (or is signed out everywhere), is removed, loses access, or when you press **Sign out all visitors**. Access is re-checked on every request. |
| `APP_GATE_EVENT_RETENTION` | `30d` | Access log rows older than this are pruned hourly. |

<Accordion title="Sign-in flow, step by step">

```text
browser                 app.example.com (ingress)         dashboard (cp.example.com)
   | GET /orders              |                                  |
   |------------------------->| check: no gate session           |
   |<-- 302 cp/gate/login?rd=https://app.example.com/orders&state=S
   |    Set-Cookie: __Host-gate_state=S (app host only)          |
   | GET /gate/login?rd=...&state=S --------------------------->|
   |                          |   not signed in: 302 /login, then back here
   |                          |   rd host must have a built-in gate
   |                          |   user must match an allow rule
   |<-- 302 https://app.example.com/orders?_gate_token=T --------|
   | GET /orders?_gate_token=T|                                  |
   |------------------------->| check: T unused, unexpired, for this host,
   |                          | state cookie matches, dashboard session live
   |<-- 302 /orders  Set-Cookie: __Host-gate_session (host only, 12h)
   | GET /orders (cookie)     |                                  |
   |------------------------->| check: session valid, user still allowed
   |                          | -> app with X-User, X-Email, X-Name
```

</Accordion>

#### Access log

Every decision is recorded with time, domain, user, decision, reason and client IP: `allowed`, `denied`, `login_redirect`, `token_issued`, `token_exchange` and `session_revoked`. Identical events in the same minute are stored as one row with a count, so busy apps do not grow the database per request. Read it on the domain's auth gate card (**Show access log**), with `levelrail-cli domains auth-gate log`, or at `GET /api/v1/apps/{name}/domains/{domain}/auth-gate/events?since=24h` (needs `read:sensitive`).

## Request limits per domain

`levelrail-cli domains limits set <app> <domain> --max-body 100MiB --read-timeout 120 --write-timeout 120` caps the request body of one domain and bounds the ingress read and write time on the connection to the app. A domain cap beats the app cap and the instance cap. 0 or unset keeps today's behavior. Allowed ranges come from the runtime settings `domains.limits_max_body_bytes` and `domains.limits_max_timeout_seconds`. Limits apply to app and standalone proxy domains. A redirect-only or maintenance-mode domain renders no proxy route, so its limits have no effect. The timeouts apply to the main upstream, not to path forwarders, and a read timeout shorter than a websocket idle period cuts that websocket. A lowered ceiling also tightens limits already stored. `domains limits clear` removes them.

## Proxy tuning per domain

`levelrail-cli domains tuning set <app> <domain> --preset websocket` picks proxy behavior by use case. The dashboard shows the same presets on the domain page under More options.

| Preset | What it changes |
| --- | --- |
| `api` | Compresses text responses with zstd or gzip and waits up to 60 seconds for the app's response headers. |
| `uploads` | Waits up to 300 seconds for response headers, for slow uploads and long jobs. |
| `streaming` | Sends each response chunk at once (server-sent events, long polling) and waits up to 300 seconds for headers. |
| `websocket` | Keeps open sockets alive for 60 seconds across a config reload and closes any socket after 24 hours at most. |

Flags given after `--preset` override it: `--compression`, `--streaming`, `--websocket`, `--dial-timeout`, `--response-timeout`, `--stream-timeout` and `--close-delay` (seconds). Compression cannot be combined with streaming or websocket, and the stream flags need websocket on. Every number must sit between the runtime settings `domains.tuning_min_timeout_seconds` and `domains.tuning_max_timeout_seconds` (`domains.tuning_max_stream_seconds` for the stream lifetime), and preset values are clamped to them. A lowered bound also tightens tuning already stored. Tuning never changes host matching, authentication or the websocket upgrade itself, and it accepts no raw proxy config. If the ingress ever rejects a config that carries domain tuning, it applies the same config again without any tuning so every other domain keeps its changes, and the running config keeps serving until then. The tuned domains then show a `tuning_dropped` condition, the ingress reports `TuningDropped`, `domains tuning get` shows `effective: false`, and the same tuning is tried again when it changes or after `APP_INGRESS_TUNING_RETRY_INTERVAL` (default `10m`). Tuning is only dropped when the config without it loads. A timeout or connection error never drops tuning. Saving needs deploy access on the app and writes an audit entry with the changed keys. `domains tuning clear` goes back to the defaults.

## Next steps

<CardGroup cols={2}>
  <Card title="Add a domain and HTTPS" href="/domains-and-ingress">
    Point DNS at your server and go live.
  </Card>
  <Card title="Certificates and wildcards" href="/domain-certificates">
    Trusted certificates, your own certificate, HSTS and wildcards.
  </Card>
  <Card title="Routing, failover and status" href="/domain-routing">
    Request flow, client IPs, failover, TCP streams and the doctor.
  </Card>
</CardGroup>
