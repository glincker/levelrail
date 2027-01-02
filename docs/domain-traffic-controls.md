---
title: "Domain traffic controls"
description: "Set per-domain traffic controls in the embedded ingress: header rules, path forwarders, country rules, caching, redirects, raw ports and limits."
"og:url": "https://docs.levelrail.com/domain-traffic-controls"
---

Every domain an app owns has its own set of traffic controls, enforced by the embedded Caddy ingress before a request reaches the container:

| Control | What it does |
| --- | --- |
| [Headers](#headers) | Set, add or remove request and response headers, plus security, CORS and "hide server" presets |
| [Forwarders](#path-forwarders) | Send matching paths to another app, an external URL, or a redirect |
| [Geo](#geolocation) | Allow or deny visitors by country |
| [Cache](#caching) | Keep responses in memory and answer repeat requests from the ingress |
| [Redirects](#redirects) | Force HTTPS, www and apex setup, aliases, trailing slash and lower case host |
| [Ports](#ports) | See the app's raw TCP/UDP ports and open one only to chosen addresses |
| [Limits](#domain-traffic-limits) | Cap the request body and set upstream read and write timeouts for one domain |

None of these needs a second proxy or a container restart. A change is stored, audited, and applied on the next ingress reconcile pass (normally within a second). Deleting a section restores the default behavior for that domain.

## Where to find it

<Tabs>
<Tab title="Dashboard">

On the **Domains** page, click a domain name. The domain page has tabs for Overview, Headers, Forwarding, Access, Cache, Redirects, Ports and Danger zone. The abuse shield moved to [Firewall](firewall): select the host under Rules, or use the Firewall limits button on the domain page. Each editor keeps an unsaved draft per tab, shows the difference before you save, and a "rules preview" lists in order what happens to a sample request. The body cap and timeouts sit on the same page in their own block; see [Domain traffic limits](#domain-traffic-limits).

</Tab>
<Tab title="CLI">

```bash
levelrail-cli domains headers <verb> <app> <domain>
levelrail-cli domains forwarders <verb> <app> <domain>
levelrail-cli domains geo <verb> <app> <domain>
levelrail-cli domains shield <verb> <app> <domain>
levelrail-cli domains cache <verb> <app> <domain>
levelrail-cli domains redirects <verb> <app> <domain>
levelrail-cli domains ports <verb> <app> <domain>
levelrail-cli domains limits <verb> <app> <domain>
```

Run any of them with `-h` for its verbs and flags. Every command accepts `--json` and `-o`.

</Tab>
<Tab title="API">

```text
GET    /api/v1/apps/{name}/domains/{domain}/policies           every section plus status, in one call
POST   /api/v1/apps/{name}/domains/{domain}/policies/preview   walk a request through draft rules
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/headers
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/forwarders
POST   /api/v1/apps/{name}/domains/{domain}/forwarders/test    try an external target before saving
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/geo
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/shield
POST/DELETE    /api/v1/apps/{name}/domains/{domain}/shield/under-attack
GET    /api/v1/system/shield/bots
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/cache
POST   /api/v1/apps/{name}/domains/{domain}/cache/purge
GET    /api/v1/apps/{name}/domains/{domain}/cache/stats
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/redirects
POST   /api/v1/apps/{name}/domains/{domain}/redirects/canonical
PUT    /api/v1/apps/{name}/domains/{domain}/redirects/aliases
GET    /api/v1/apps/{name}/domains/{domain}/ports
PUT/DELETE /api/v1/apps/{name}/domains/{domain}/ports/{port}/restrict
GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/limits
GET    /api/v1/system/geoip?ip=
```

A rejected change returns `400` with a `fields` list (`{"field": "rules[2].name", "message": "..."}`) so a client can show the error next to the input.

</Tab>
</Tabs>

## Order of evaluation

For a request to a domain with controls configured, the ingress runs, in order:

1. Abuse shield (allowlist, bad bots, body size, per-client rate and concurrency)
2. Redirects (lower case host, force HTTPS, trailing slash)
3. Geo rule
4. Headers: request rules, CORS, then response rules and presets
5. The existing WAF, rate limit and basic auth, if configured
6. Cache lookup
7. Forwarders, first match wins
8. The domain's own app

Maintenance mode and a whole-domain redirect still take precedence over everything above, exactly as before.

## Where controls are enforced

Every control on this page runs in the built-in ingress. When a domain is served through another reverse proxy, the controls apply only if that proxy provably forwards to the ingress:

| Domain served by | Controls enforced |
|---|---|
| The built-in ingress (`enforcement.mode: levelrail`) | All |
| A managed Traefik route whose last verification proved delivery (`proxy:traefik`) | All |
| A managed Traefik route not yet proven (`proxy:traefik`, `route_unverified`) | None reported, the dashboard shows **Saved, not enforced** |
| A proxy this server does not manage (`proxy:external`) | None reported |
| Not routed (`none`) | None |

See [behind an existing proxy](/behind-an-existing-proxy#traffic-controls-behind-a-proxy) for the full matrix and how to prove a route.

## Headers

Rules are evaluated in order. Each rule has a side (`request` or `response`), an operation (`set`, `add` or `remove`), a name, and (except for `remove`) a value.

- Request rules change what the app receives.
- Response rules apply after the app answers, so they override the app's own value. A later rule overrides an earlier one, and any rule overrides a preset.
- Header names must be valid RFC 9110 tokens. Values cannot contain line breaks or control characters, and are capped by `APP_DOMAIN_POLICY_MAX_HEADER_VALUE_LEN`. Operator text is never expanded as a Caddy placeholder, so a value like `{env.SECRET}` is sent literally.
- These names are reserved by the ingress and refused: `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `Keep-Alive`, `Upgrade`, `TE`, `Trailer`, `Proxy-Connection`, `Forwarded`, `X-Real-IP`, `Proxy-Authorization` and every `X-Forwarded-*` header. `X-Forwarded-Prefix` has its own option, `forwarded_prefix`. `X-Cache` and `Cache-Status` are reserved for the cache.

### Presets

| Preset | Adds |
| --- | --- |
| Security headers | `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: strict-origin-when-cross-origin`, a basic `Permissions-Policy`, and `Strict-Transport-Security` |
| CORS | `Access-Control-Allow-*` for the listed origins, and (unless turned off) an ingress answer to `OPTIONS` preflights |
| Hide server | Removes `Server` and `X-Powered-By` from every response |

HSTS is only accepted when the domain has a publicly trusted certificate: ACME enabled, an uploaded certificate, or TLS terminated by your own proxy. Sending HSTS with a self-signed certificate would lock visitors out, so the API refuses it. When the ingress terminates TLS, HSTS is only sent on HTTPS responses.

CORS echoes the request's `Origin` back only when it is in the list, and adds `Vary: Origin`. `*` allows any origin but cannot be combined with credentials.

```bash
levelrail-cli domains headers preset my-app example.com security
levelrail-cli domains headers preset my-app api.example.com cors --origin https://app.example.com --credentials
levelrail-cli domains headers add my-app example.com --side response --op set --name Cache-Control --value "public, max-age=60"
```

## Path forwarders

A forwarder sends requests that match a path somewhere other than the domain's app. Rules are checked in order, the first match wins, and a request no rule matches goes to the app as usual.

| Field | Meaning |
| --- | --- |
| `match.kind` | `prefix` (segment aware: `/api` matches `/api` and `/api/x`, never `/apix`), `exact`, or `regex` (Go RE2, capped by `APP_DOMAIN_POLICY_MAX_REGEX_LEN`) |
| `match.methods` | Optional method list; empty matches every method |
| `action` | `app` (another Levelrail app by name), `url` (an external `http(s)` URL), or `redirect` |
| `strip_prefix` | Remove the matched prefix before forwarding (prefix rules only) |
| `rewrite_prefix` | Prepend a path; an external URL's own path is used when this is empty |
| `host` | `preserve` (default for apps), `upstream` (default for URLs, sends the target's own host) or `custom` with `host_value` |
| `websocket` | `false` refuses WebSocket upgrades on this path; upgrades pass through by default |
| `timeout_seconds` | Response header timeout; 0 uses `APP_FORWARDER_TIMEOUT` |

An `app` target uses the same upstream the app's own domain routes to; if that app is not running, the rule answers `502` with a plain explanation rather than falling back to the default app.

### Redirects from an external target

A `url` target knows nothing about your domain, so a redirect it sends would move the visitor to the target's own address. The ingress rewrites the `Location` header back onto your domain and matched path, for absolute, protocol relative and root relative values that point at the target (or at `host_value`) inside its base path. The rewritten value is a path without a host, so the visitor keeps the scheme and port they used. Redirects to any other host or outside the base path are passed on unchanged, and so is an `http` target's redirect to its own `https` address: use the `https` URL as the target instead. Page bodies are not rewritten, so absolute links inside HTML still point where the target wrote them.

### Test a target before saving

For a `url` target, **Test target** on the Forwarding tab (or `domains forwarders test`) sends one request to it the way the ingress would, without saving anything. It reports the status, the `Host` it sent, the address it asked for, any redirect and where your visitors would be sent, and a plain reason when the target is refused, does not resolve, fails TLS or answers with an error. The CLI exits non-zero when the test fails. The test obeys the same outbound rules as the ingress, waits at most 5 seconds, and is limited per user by the runtime setting `ingress.forwarder_tests_per_minute`.

```bash
levelrail-cli domains forwarders test my-app example.com --url https://docs.example.org --path /docs
```

### Outbound safety

An external URL is resolved and every address it resolves to is checked, both when you save and again on every ingress pass (cached for a minute), so a DNS record changed later to point at an internal address is caught. Refused targets:

- loopback and this server's own addresses, unless `APP_FORWARDER_ALLOW_LOOPBACK=true`
- private and carrier grade NAT ranges, unless `APP_FORWARDER_ALLOW_PRIVATE_NETWORKS=true`
- link-local and cloud metadata addresses (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::/32`, `100.100.100.200`), always
- IPv6 addresses with a zone, and the transition ranges `64:ff9b:1::/48` and `2001::/32`, always. NAT64 and 6to4 addresses follow the rule of the IPv4 address inside them.

The ingress dials the checked address directly (with the original name for TLS), so a lookup at request time cannot be steered elsewhere. A rule whose target is refused answers `502`.

A forwarder to an external URL whose host is the domain itself is refused, and so is a redirect to a path the same rule would match again.

```bash
levelrail-cli domains forwarders add my-app example.com --path /api --app my-api --strip-prefix
levelrail-cli domains forwarders add my-app example.com --path /docs --url https://docs.example.org --host upstream
levelrail-cli domains forwarders add my-app example.com --path /old --kind exact --redirect https://example.com/new --redirect-status 308
levelrail-cli domains forwarders add my-app example.com --path /api --app beta-api --header X-Beta=1 --header-regex X-Tenant="^(acme|blue)$"
```

## Geolocation

A geo rule is an allow list (only these countries) or a deny list (everyone but these) of ISO 3166-1 alpha-2 codes, plus what to do with a blocked visitor: a plain `403` (or `404`, `451`), a redirect, or your own HTML page.

- Private, loopback and link-local addresses are never blocked by country.
- Addresses and ranges in `exempt` always pass.
- `unknown` decides requests whose country cannot be determined: `allow` (default) or `block`.

### Country sources

The ingress needs a country source. Without one, geo rules are saved but inactive, and the dashboard and `GET .../policies` say so.

| Source | How it works |
| --- | --- |
| Proxy header | A CDN or proxy in front adds the visitor's country, for example Cloudflare's `CF-IPCountry`. The header is honoured only when the connection comes from an address in `APP_INGRESS_TRUSTED_PROXIES`; anyone else could send it. Set the name with `APP_GEOIP_COUNTRY_HEADER` (default `CF-IPCountry`). |
| Local database | Point `APP_GEOIP_DB` at an `.mmdb` country or city database. Nothing is downloaded by Levelrail; refresh the file yourself and restart. |
| None | No rule is enforced. |

`APP_GEOIP_SOURCE` picks `auto` (default: the header when trusted proxies are configured, the database when it loads, header first), `header`, `mmdb` or `none`.

Two databases work out of the box:

- MaxMind GeoLite2 Country: free, but needs a MaxMind account and licence key to download, and its EULA applies (including keeping the file updated).
- DB-IP IP to Country Lite: free under CC BY 4.0, no account. Attribution is required wherever you show the data, for example "IP geolocation by DB-IP".

The database is read with [`oschwald/maxminddb-golang`](https://github.com/oschwald/maxminddb-golang) (ISC licence).

Check what a lookup returns:

```bash
levelrail-cli domains geo lookup 81.2.69.160
curl -H "Authorization: Bearer $APP_API_TOKEN" "$APP_API_URL/api/v1/system/geoip?ip=81.2.69.160"
```

The lookup tool only consults the database; the header source depends on the visitor's proxy and cannot be simulated.

```bash
levelrail-cli domains geo set my-app example.com --mode deny --countries RU,KP --exempt 203.0.113.0/24
levelrail-cli domains geo set my-app shop.example.com --mode allow --countries US,CA --action redirect --redirect-url https://example.com/unavailable
```

## Bot and abuse shield

A scraper or bot flood should not be able to run up your bandwidth or take an app down. The shield limits what one client can cost a domain, at the ingress, before the request reaches your app. It never shows a challenge page.

| Field | Meaning |
|---|---|
| `rate_per_minute`, `burst` | Sustained per client IP request rate and bucket size (burst defaults to a sixth of the rate) |
| `max_concurrent` | Requests one client IP may have in flight |
| `max_body_bytes` | Larger request bodies are refused with `413` |
| `block_bots`, `bot_agents` | Refuse user agents on the denylist plus your own fragments with `403` |
| `allow` | IPs and CIDR ranges the shield never touches |
| `retry_after_seconds` | Sent with `429` for rate and concurrency rejections |
| `tarpit_ms` | Hold a rejected request this long before answering, capped by `APP_SHIELD_TARPIT_MAX`, and only while a tarpit slot is free |

The shield's body cap is a separate setting from the per-domain body cap. The per-domain cap and timeouts are described in [Domain traffic limits](#domain-traffic-limits).

Rate and concurrency rejections return `429` with `Retry-After`. Verifying good bots by reverse DNS is not part of the shield, so add search engine ranges to `allow` if you need them.

The bot denylist ships as data (`internal/trafficpolicy/shield_bots.txt`, shown in Firewall under Rules and by `levelrail-cli domains shield bots`). Point `APP_SHIELD_BOT_LIST_FILE` at your own file (one lower case fragment per line, `#` comments) to replace it; changes apply when the ingress config next reloads.

**Under attack mode** is one switch for an emergency. It clamps the rate, burst and concurrency to `APP_SHIELD_ATTACK_RATE_PER_MINUTE`, `APP_SHIELD_ATTACK_BURST` and `APP_SHIELD_ATTACK_MAX_CONCURRENT` (or keeps your limits when they are already tighter) and refuses listed bots. It works even when the shield is off, lasts `APP_SHIELD_ATTACK_DEFAULT_DURATION` unless you pass a duration (at most `APP_SHIELD_ATTACK_MAX_DURATION`), and ends on its own with no further action.

```bash
levelrail-cli domains shield set web example.com --rate 120 --max-concurrent 20 --block-bots
levelrail-cli domains shield under-attack web example.com --minutes 60
levelrail-cli domains shield stand-down web example.com
```

### Defaults and the recommended limits

Nothing is limited until you ask: a domain has no shield by default, and an upgrade never adds one. Under attack mode works without a shield for emergencies only. For a quick start, the app's **Domains** page has an **Abuse protection** card (and `levelrail-cli domains shield recommend <app>`) that turns on a sensible per-visitor rate and concurrency limit, `APP_SHIELD_RECOMMENDED_RATE_PER_MINUTE` (600), `APP_SHIELD_RECOMMENDED_BURST` (100) and `APP_SHIELD_RECOMMENDED_MAX_CONCURRENT` (50). It follows three rules:

- It only touches domains with no shield row. A domain with any shield, even a disabled one, is left as it is.
- Bad bot blocking is a separate opt-in (`--block-bots`), because the shipped list includes AI crawlers some owners want.
- It refuses while a proxy (a Cloudflare proxied record or a TLS terminating proxy) hides client addresses and `APP_INGRESS_TRUSTED_PROXIES` is empty, since every visitor would look like one client.

Preview first with `--dry-run`, or the Preview button.

Client addresses live only in a per-domain in-memory table capped by `APP_SHIELD_MAX_TRACKED_IPS` (least recently seen evicted first). They are never logged or stored. Only counts by reason are kept, and the app **Traffic** tab, `GET /api/v1/apps/{name}/traffic` and `levelrail-cli traffic` show them as `shield`.

## Caching

Caching is per domain and off by default. Each rule matches a path (prefix, exact or regex) and says how long to keep a response.

- Only `GET` and `HEAD` are cached; a `HEAD` can be answered from a stored `GET`.
- Never cached: requests with `Authorization`, requests with a `Cookie` (unless the rule sets `cache_with_cookies`), range requests, upgrades, and `Cache-Control: no-store` requests. Responses with `Set-Cookie`, `Cache-Control: private`, `no-store` or `no-cache`, `Vary: *`, a `Vary` on a header the rule does not list, a partial content range, or a status outside the rule's list (default `200`).
- TTL: the app's `s-maxage`, then `max-age`, then the rule's `ttl_seconds`. With `override_upstream`, the rule's TTL always wins. A TTL of 0 means "do not store". TTLs are capped by `APP_INGRESS_CACHE_MAX_TTL`.
- Stale while revalidate: after an entry expires, the first request fetches a fresh copy from the app, and requests arriving while that fetch is running get the expired copy, marked `STALE`, for up to `stale_while_revalidate_seconds`.
- Key: the request host, path and query, `Accept-Encoding`, and the rule's `vary` headers. Entries from one host are never served for another.
- Every response on a cached path carries `X-Cache: HIT`, `MISS`, `STALE` or `BYPASS`, and a hit has an `Age` header. A hit answers `If-None-Match` or `If-Modified-Since` with `304` when the validators match.
- More rule options: `never` (do not cache these paths), `stale_if_error_seconds`, `ignore_query_params`, `key_cookies` (needs `cache_with_cookies`). Purge also works by cache tag, and the **Cache static assets** preset adds a ready made rule. See [CDN and caching](/cdn-and-caching).

The cache lives in the control plane's memory: a least recently used store capped by `APP_INGRESS_CACHE_MAX_BYTES` (default 64 MiB) across every domain, with single responses capped by `APP_INGRESS_CACHE_MAX_OBJECT_BYTES` (default 2 MiB) or the domain's own lower `max_object_bytes`. It is per instance, starts empty after a restart, and is not shared between nodes.

```bash
levelrail-cli domains cache add my-app example.com --path /static --ttl 3600
levelrail-cli domains cache purge my-app example.com --prefix /static
levelrail-cli domains cache purge my-app example.com --url "/pricing?plan=pro"
levelrail-cli cache purge my-app --tag blog
levelrail-cli domains cache stats my-app example.com
```

## Redirects

Whole-domain redirects (one host to a target URL) still use [domain redirects](/domain-edge-controls#domain-redirects); the controls here build on them.

### Force HTTPS

How plain HTTP is handled depends on where TLS ends, and the Redirects tab says which case applies:

| Setup | Behavior |
| --- | --- |
| The ingress terminates TLS and listens on port 80 | Every domain is already redirected to HTTPS with `308` ("Handled here"). |
| A proxy in front terminates TLS (`tls_terminated_upstream`) | With force HTTPS off, redirecting is up to your proxy ("Handled by your proxy"). With it on, the ingress redirects requests whose `X-Forwarded-Proto` is `http`, trusting that header only from `APP_INGRESS_TRUSTED_PROXIES`. |
| The ingress does not listen for plain HTTP | Nothing to redirect. |

The redirect goes to the public HTTPS port (`public_https_port`), so an internal port such as `:8443` never leaks into a URL. The status is `308` by default, which keeps the method and body, or `301`.

### www and apex

Three presets: **Redirect www to apex**, **Redirect apex to www**, or **Serve both**. Choosing a redirect preset:

1. Adds the other host to the app if it is missing (this part needs the `write` ability, like adding any domain), and shows the DNS record to create for it.
2. Installs a redirect from the non canonical host to the canonical one that keeps path and query.

A preset is refused when the other host belongs to another app, when either host is a wildcard, when it would create a loop, or when either host already redirects somewhere else (pass `replace` to overwrite). A host in maintenance mode keeps answering `503` before any redirect, and the page warns about it.

### Aliases

Pick one of the app's domains as the primary and mark others as aliases: each alias redirects to the primary with path and query kept, using `301`, `302`, `307` or `308`. Domains you unmark stop redirecting to the primary.

### Normalisation

- Trailing slash: `add` (paths without a file extension get a slash), `remove`, or `off` (default). Uses `308`.
- Lower case host: redirects `Example.COM` to `example.com`. Off by default.

The tab walks `http://www.example.com/a?x=1`, `http://example.com/a` and `https://www.example.com/a` through your settings and shows each hop with its status code before you save.

```bash
levelrail-cli domains redirects force-https my-app example.com on
levelrail-cli domains redirects canonical my-app example.com www-to-apex
levelrail-cli domains redirects alias my-app example.com --alias example.net --alias example.org --status 308
levelrail-cli domains redirect set my-app example.com --preset apex-to-www
```

### Move redirects as CSV

```bash
levelrail-cli domains redirects export --out redirects.csv
levelrail-cli domains redirects import redirects.csv        # dry run
levelrail-cli domains redirects import redirects.csv --yes
```

Columns are `app,domain,target_url,status_code`. This covers target redirects of app domains (`domains redirect set`), not the force HTTPS, canonical or slash settings. Duplicate rows, unknown domains and loops are named by line, and nothing is applied while any line has a problem. Redirects missing from the file are kept.

## Ports

Raw TCP and UDP port forwards are app streams ([raw TCP streams](/domain-routing#raw-tcp-streams-forwarding-a-non-http-port)); the Ports tab and `domains ports show` list them for the domain's app with their target, who may reach them, and conflicts: another stream on the same port, the HTTP ingress port, or a container that already publishes the port.

"Open this port only to these IPs" writes [firewall rules](/domains-and-ingress#firewall-ports-80-and-443): one allow rule per address or range, then a deny for everyone else, all labelled `domain-ports:PORT/PROTO`. Removing the restriction deletes exactly those rules.

```bash
levelrail-cli domains ports restrict my-app example.com 5432 --source 203.0.113.10 --source 198.51.100.0/24
levelrail-cli domains ports unrestrict my-app example.com 5432
```

## Limits

Every cap has a default and an environment override on the control plane.

| Variable | Default | Caps |
| --- | --- | --- |
| `APP_DOMAIN_POLICY_MAX_HEADER_RULES` | 50 | Header rules per domain |
| `APP_DOMAIN_POLICY_MAX_FORWARDERS` | 50 | Forwarders per domain |
| `APP_DOMAIN_POLICY_MAX_MATCH_HEADERS` | 5 | Header matches per forwarder rule |
| `APP_DOMAIN_POLICY_MAX_CACHE_RULES` | 20 | Cache rules per domain |
| `APP_DOMAIN_POLICY_MAX_REGEX_LEN` | 256 | Bytes in a path or regex |
| `APP_DOMAIN_POLICY_MAX_HEADER_VALUE_LEN` | 4096 | Bytes in a header value |
| `APP_DOMAIN_POLICY_MAX_GEO_EXEMPT` | 256 | Geo exempt entries |
| `APP_DOMAIN_POLICY_MAX_BODY_BYTES` | 65536 | Custom geo page size |
| `APP_FORWARDER_TIMEOUT` | 30s | Default forwarder response header timeout |
| `APP_FORWARDER_MAX_TIMEOUT` | 10m | Largest per-rule timeout |
| `APP_FORWARDER_DIAL_TIMEOUT` | 5s | Forwarder connect timeout |
| `APP_INGRESS_CACHE_MAX_BYTES` | 67108864 | Whole in-memory cache |
| `APP_INGRESS_CACHE_MAX_OBJECT_BYTES` | 2097152 | One cached response |
| `APP_INGRESS_CACHE_MAX_TTL` | 168h | Any cache TTL |
| `APP_SHIELD_MAX_TRACKED_IPS` | 20000 | Client addresses tracked per domain |
| `APP_SHIELD_RETRY_AFTER_SECONDS` | 30 | Default `Retry-After` |
| `APP_SHIELD_MAX_RETRY_AFTER_SECONDS` | 3600 | Largest configurable `Retry-After` |
| `APP_SHIELD_TARPIT_MAX` | 5s | Longest rejection delay |
| `APP_SHIELD_TARPIT_SLOTS` | 256 | Rejections that may be delayed at once |
| `APP_SHIELD_MAX_BOT_AGENTS` | 128 | Extra bot fragments per domain |
| `APP_SHIELD_ATTACK_RATE_PER_MINUTE` | 60 | Per client rate ceiling under attack |
| `APP_SHIELD_ATTACK_BURST` | 10 | Burst ceiling under attack |
| `APP_SHIELD_ATTACK_MAX_CONCURRENT` | 4 | Concurrency ceiling under attack |
| `APP_SHIELD_ATTACK_DEFAULT_DURATION` | 1h | Under attack default length |
| `APP_SHIELD_ATTACK_MAX_DURATION` | 24h | Longest under attack window |
| `APP_SHIELD_BOT_LIST_FILE` | none | Replaces the shipped bot denylist |
| `APP_DOMAIN_LIMITS_MAX_BODY_BYTES` | 1073741824 | Largest body cap a domain may set (runtime setting `domains.limits_max_body_bytes`) |
| `APP_DOMAIN_LIMITS_MAX_TIMEOUT_SECONDS` | 3600 | Largest read or write timeout a domain may set (runtime setting `domains.limits_max_timeout_seconds`) |

## Domain traffic limits

A domain can have its own request body cap and its own upstream read and write timeouts. They override the app and instance values for that domain only. Leave a field at 0 to keep the app or instance value.

| Setting | Field | Allowed values | Meaning |
| --- | --- | --- | --- |
| Body cap | `max_body_bytes` | 0, or 1 MiB up to the body ceiling | Largest request body for this domain. Larger bodies get `413`. |
| Read timeout | `read_timeout_seconds` | 0, or 1 up to the timeout ceiling | Seconds the ingress waits to read from the app. |
| Write timeout | `write_timeout_seconds` | 0, or 1 up to the timeout ceiling | Seconds the ingress waits to write to the app. |

The body ceiling defaults to 1 GiB and the timeout ceiling to 3600 seconds. Both come from the runtime settings `domains.limits_max_body_bytes` and `domains.limits_max_timeout_seconds`, seeded by `APP_DOMAIN_LIMITS_MAX_BODY_BYTES` and `APP_DOMAIN_LIMITS_MAX_TIMEOUT_SECONDS`. A value above a ceiling is refused with `400` and the message names the limit. Lowering a ceiling also tightens limits already stored.

The timeouts apply to the main upstream, not to path forwarders. A read timeout shorter than a WebSocket's idle period will cut that connection. The limits apply to app and standalone proxy domains only. A redirect-only or maintenance-mode domain renders no proxy route, so its limits do nothing there. Changes apply on the next ingress reconcile pass.

On the domain page, the **Traffic limits** block has three fields. The body cap is entered in MB, and the timeouts in seconds. Save stays disabled until a value changes or while a field is invalid. Reset appears once the domain has its own limits and removes them.

```bash
levelrail-cli domains limits get my-app example.com
levelrail-cli domains limits set my-app example.com --max-body 100MiB --read-timeout 120 --write-timeout 120
levelrail-cli domains limits set my-app example.com --read-timeout 0
levelrail-cli domains limits clear my-app example.com
```

`set` changes only the flags you pass, and `0` clears one value. `clear` goes back to the app and instance values.

```text
GET    /api/v1/apps/{name}/domains/{domain}/limits    read
PUT    /api/v1/apps/{name}/domains/{domain}/limits    deploy
DELETE /api/v1/apps/{name}/domains/{domain}/limits    deploy
```

The PUT body is `{"max_body_bytes": 104857600, "read_timeout_seconds": 120, "write_timeout_seconds": 120}`. The response is the stored limits, with the current ceilings and the minimum body size, so a client can show the same bounds the dashboard does.

Status: built and covered by unit tests for the API, the CLI and the dashboard control. Body cap proven on a real host (arm64 Ubuntu VM, 2026-11-08): a request over the cap answered 413 when the application read the body, and the cap is enforced only when the application reads the body. Timeouts have no real-host run, and the dashboard control has not been checked in a browser at narrow or wide widths.

## Permissions and audit

| Action | Ability |
| --- | --- |
| Read any section, preview, cache stats, geo lookup | `read` |
| Change or delete headers, forwarders, geo, cache, redirect settings, canonical and aliases; purge the cache | `deploy`, the same tier as other per-domain routing settings |
| Attach the www or apex counterpart while applying a preset | additionally `write` |
| Restrict or unrestrict a port | `write:sensitive`, the same tier as firewall rules |
| Read the body cap and timeouts | `read` |
| Set or clear the body cap and timeouts | `deploy`. The domain page disables these controls for a user without it (see below). |

On the domain page, a user whose role lacks `deploy` sees the TLS, redirect and more options cards disabled. A single line above them says: "You have read-only access. Ask an admin for deploy access to change these settings." The Danger zone is outside that block and is not affected. The page only disables the controls. The API still checks `deploy` on every write, so a request sent straight to the API is refused.

Status: built and unit tested for the disabled state. Not checked in a browser as a viewer or an admin at narrow or wide widths.

Every change is recorded in the audit log like any other API write.

## Next steps

<CardGroup cols={2}>
<Card title="Domains and ingress" href="/domains-and-ingress">

TLS, WAF, maintenance mode and the rest of the ingress.

</Card>
<Card title="Load balancing" href="/load-balancing">

Balance traffic across an app's replicas.

</Card>
</CardGroup>
