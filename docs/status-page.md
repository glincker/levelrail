---
title: "Public status page"
description: An opt-in public status page with operator-chosen components, 90 day uptime bars, incidents, maintenance announcements and an RSS feed.
"og:url": "https://docs.levelrail.com/status-page"
---

The control plane can serve a read-only status page for your users. It is off until you turn it on. It lists only the components you choose, under public names you choose, and nothing else.

## What it shows

- An overall banner: all systems operational, degraded performance, service disruption, or maintenance in progress.
- Each component with its current status and a 90 day uptime bar (one bar per UTC day).
- Active incidents and recent resolved ones (14 days), with their timeline of updates.
- Scheduled and in-progress maintenance, and recently completed maintenance (14 days).
- Links to an RSS feed and a JSON version of the same data.

The page is server-rendered HTML with no JavaScript. It works in light and dark mode and is usable with a keyboard and a screen reader: status is always written as text as well as color, and each uptime bar has a text label.

## What it never shows

The public view is a fixed whitelist: page title and description, component public names, statuses, uptime numbers, and the incident and maintenance text you write. It never includes component targets (app names, hostnames, health check URLs), error messages, IDs of internal resources, node names or metrics. A privacy test fails the build if someone adds a field to the public payload without review.

Incident and maintenance text is escaped. Only paragraphs, line breaks, `- ` lists, `**bold**`, `` `code` `` and `http(s)` links are formatted; raw HTML is shown as text.

## Set it up

<img src="/assets/screenshots/status-page-settings-light.png" alt="Levelrail status page settings with the page switched off, and a title and custom domain field" className="block dark:hidden" />
<img src="/assets/screenshots/status-page-settings.png" alt="Levelrail status page settings with the page switched off, and a title and custom domain field" className="hidden dark:block" />

<Tabs>
<Tab title="Dashboard">

Open **Settings, Status page**, switch the page on, set a title and description, and add components.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli status-page set --enable --title "Acme status" --description "Live service health"
levelrail-cli status-page components add --kind app --target web --name "Website"
levelrail-cli status-page components add --kind domain --target example.com --name "Marketing site"
levelrail-cli status-page components add --kind check --target https://api.example.com/health --name "API"
levelrail-cli status-page preview
```

</Tab>
</Tabs>

The page is then served at `/public/status` on the control plane host, with `/public/status.json`, `/public/status.rss` and `/public/status.atom` next to it.

### Component kinds

| Kind | Target | How its status is measured |
| --- | --- | --- |
| `app` | an app name | the app's reconcile conditions: healthy is operational, reconciling is degraded, attention needed is an outage, stopped on purpose shows as maintenance |
| `domain` | a hostname | the existing domain DNS check: connected is operational, not resolving or resolving elsewhere is an outage |
| `check` | an `http` or `https` URL | a `GET` every sample interval: 2xx and 3xx operational, 4xx degraded, 5xx or unreachable an outage |
| `monitor` | an [uptime monitor](/monitors) | the monitor's confirmed state: up is operational, degraded or recovering is degraded, down is an outage. Monitors must be enabled. |

HTTP checks go through the same SSRF guard as webhooks, so a URL that resolves to a private address is not probed and reports unknown. A component whose status is unknown records no sample and is left out of uptime.

The uptime bars are built from the samples the control plane itself records while the page is enabled (one per component per `APP_STATUS_PAGE_SAMPLE_INTERVAL`, default `1m`). There is no backfill: days before you enabled the page show as "no data". A day's bar is red when at least 5 percent of its samples failed, yellow when some samples failed or were degraded, and green otherwise. Uptime is the share of samples that were not outages.

## Response time chart

The public page can show a response time line for each app component, drawn as inline SVG with no script. It is off by default. Turn on the `status_page.response_chart` runtime setting (or set `APP_STATUS_RESPONSE_CHART=true`). The chart uses the stored results of the app's liveness probe, so an app without one has no chart. Only the component display name is published, never the probe URL.

## Password

Set a password under **Settings, Status page** (or send `password` with `PUT /api/v1/status-page`, 8 to 72 characters; an empty string removes it). The page, JSON, RSS and Atom feeds, badges, history, incident pages and the subscribe form then ask for it with HTTP Basic authentication. Any user name works. Guesses are limited to 10 per minute per address (behind a tunnel or reverse proxy every visitor has the same address, so one guesser can block others whose password is not yet accepted), responses are not cached, and only the bcrypt hash is stored. An embedded badge image will no longer load for people without the password, and addresses already subscribed keep getting mail.

## Incidents and maintenance

Post an incident with an impact (`none`, `minor`, `major`, `critical`) and the affected components. Minor impact marks those components degraded and major or critical marks them as an outage, on top of what probes report, until the incident is resolved. Each update moves the incident through `investigating`, `identified`, `monitoring`, `resolved` and is added to its timeline.

Maintenance has a start, an end and a status of `scheduled`, `in_progress` or `completed`. Affected components show as "maintenance" while it is active. Domain maintenance with no end time appears as an `in_progress` entry marked **ongoing** (`ongoing: true`, no `ends_at`) and moves to `completed` when maintenance ends.

```bash
levelrail-cli status-page incidents create --title "Slow payments" --impact minor --component sc_abc --body "We are **investigating** elevated latency."
levelrail-cli status-page incidents update si_123 --status resolved --body "Fixed at 14:05 UTC."
levelrail-cli status-page incidents create --kind maintenance --title "Database upgrade" --starts 2026-10-01T02:00:00Z --ends 2026-10-01T03:00:00Z
```

When you post maintenance in the dashboard that affects `app` components and has both a start and an end, a ticked box offers to mute alerts for those apps during the window. It creates a normal [mute](/alerts#how-do-i-mute-an-alert). Untick it to keep alerts on.

In the dashboard you can rename and reorder components, past announcements are folded under the open ones with their maintenance window and affected components, and incidents have **Export CSV**.

## Extra status pages

Add pages under **Components** in the status page settings, or with `/api/v1/status-page/pages`. Each one lives at `/public/status/p/<slug>`, has its own title, password and publish switch, and shows only the components you move to it. A new page is off until you publish it.

A component sits on one page only, and components you never move stay on the main page. A page that still holds components cannot be deleted, so its history does not move to the main page by accident. A webhook can follow one extra page (`status-page webhooks add --page SLUG`) and receives only that page's events. Extra pages show only instance wide maintenance windows, and have no email subscriptions or custom domain. The CLI has `status-page pages list|add|set|components|delete`. `APP_STATUS_PAGES_MAX` seeds the page limit (default 20), and the setting `status_page.max_pages` overrides it.

## Custom domain

Set a custom domain (`status-page set --domain status.example.com`) to serve the page at the root of that host. Point its DNS record at this control plane; the domain is routed and its TLS certificate issued automatically, the same as an app domain. On that host only `/`, `/status.json`, `/status.rss`, `/status.atom`, `/status/history`, `/status/badge.svg`, `/status/incidents/{id}` (and the `/public/status*` paths) are served, and every other path, including the dashboard and the API, returns 404.

## Groups, branding and richer pages

Components can be put into named groups (`status-page group add`, then `status-page components set <id> --group NAME --description TEXT`). The page shows each group as a collapsible section (plain `<details>`, no JavaScript) with its worst member status, and the component description under its name. Ungrouped components come first.

Branding is set with `status-page set`: an accent colour (`#RRGGBB`), a logo, plain text about section, a website link, a noindex switch (off by default, so the page is indexable) and the footer credit (on by default). The logo must be an `https` URL on a public host; the page's Content Security Policy allows images from that origin only, and the logo is never fetched by the control plane. The page stays noindex after upgrade until you switch it off.

A component with no probe data in the window reads "No data" rather than "Operational". Each of the 90 day bars is coloured by its weighted downtime share: one failed probe among many paints a faint amber mark, and the bar reaches solid red only at the outage share below. Uptime is time-weighted: a degraded probe counts as a fraction of a failed one.

| Path | What it serves |
| --- | --- |
| `/public/status.atom` | Atom 1.0 feed of incidents and maintenance |
| `/public/status/history` | The full archive, paginated, with All, Incidents and Maintenance tabs as links (`?tab=incidents&page=2`) |
| `/public/status/incidents/{id}` | One incident with its update timeline |
| `/public/status/badge.svg` | Shields-style badge of the overall state; `?component={id}` for one component (the ID is in the JSON) |

All of them use the same cache, ETag, rate limit and Content Security Policy as the page. Incident and component text is HTML-escaped, and the badge escapes every text it draws.

### Tuning

Set on the control plane. Invalid values fall back to the default.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_STATUS_DEGRADED_WEIGHT` | `0.5` | Downtime weight of a degraded probe, 0 to 1 |
| `APP_STATUS_DAY_OUTAGE_SHARE` | `0.05` | Weighted downtime share at which a day bar is fully red |
| `APP_STATUS_ABOUT_MAX` | `1000` | Longest about text |
| `APP_STATUS_DESCRIPTION_MAX` | `200` | Longest component description |
| `APP_STATUS_GROUP_NAME_MAX` | `60` | Longest group name |
| `APP_STATUS_GROUPS_MAX` | `30` | Most groups |
| `APP_STATUS_LOGO_URL_MAX` | `512` | Longest logo and website URL |
| `APP_STATUS_HISTORY_PAGE_SIZE` | `10` | Entries per history page |
| `APP_STATUS_HISTORY_DAYS` | `90` | Seeds the live setting `statuspage.history_days`, how far back the archive reaches |

## Operating it

- Public reads are rate limited per client IP (`APP_STATUS_PAGE_RATE_LIMIT_RPM`, default `120`), and the built view is cached (`APP_STATUS_PAGE_CACHE_TTL`, default `30s`). Responses carry `Cache-Control` and an `ETag`, so a CDN or browser can revalidate cheaply. Page responses also carry a restrictive Content-Security-Policy (`default-src 'none'`, inline styles only).
- The public routes need no authentication. They are on the public allowlist, with a reason, in the authorization matrix test. Management routes under `/api/v1/status-page` need the `read` or `write` ability and are checked against the `status-page` resource, so an IAM policy can grant or deny them.
- Sampling runs only while the page is enabled. `APP_STATUS_PAGE_CHECK_TIMEOUT` (default `8s`) caps each probe.
- The environment variables are `APP_STATUS_PAGE_SAMPLE_INTERVAL`, `APP_STATUS_PAGE_CACHE_TTL`, `APP_STATUS_PAGE_CHECK_TIMEOUT` and `APP_STATUS_PAGE_RATE_LIMIT_RPM`.
- Rate limiting uses the TCP peer address, and `X-Forwarded-For` is not trusted. Behind a reverse proxy, all visitors share the proxy's budget, so raise the limit or cache at the proxy.

## API

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/public/status`, `/public/status.json`, `/public/status.rss`, `/public/status.atom`, `/public/status/history`, `/public/status/incidents/{id}`, `/public/status/badge.svg` | none (opt-in, rate limited) |
| `GET` | `/api/v1/status-page` | `read` |
| `PUT` | `/api/v1/status-page` | `write` |
| `GET` | `/api/v1/status-page/preview` | `read` |
| `GET` `POST` | `/api/v1/status-page/components` | `read`, `write` |
| `PUT` `DELETE` | `/api/v1/status-page/components/{id}` | `write` |
| `GET` `POST` | `/api/v1/status-page/groups` | `read`, `write` |
| `PUT` `DELETE` | `/api/v1/status-page/groups/{id}` | `write` |
| `GET` `POST` | `/api/v1/status-page/incidents` | `read`, `write` |
| `POST` | `/api/v1/status-page/incidents/{id}/updates` | `write` |
| `DELETE` | `/api/v1/status-page/incidents/{id}` | `write` |
| `GET` `POST` | `/api/v1/status-page/incident-templates` | `read`, `write` |
| `PUT` `DELETE` | `/api/v1/status-page/incident-templates/{id}` | `write` |

Incident templates save a reusable incident draft. A template has `name` (unique, up to 140 characters), `title` (required, up to 140), `status` (default `investigating`), `impact` (`none`, `minor`, `major` or `critical`, default `none`) and `body`. A duplicate name returns 409, and creating one past the `status_page.templates_max` setting (default 50, range 1 to 500) is refused with 409.

```bash
curl -X POST $API/api/v1/status-page/incident-templates -H "Authorization: Bearer $TOKEN" -d '{"name":"Database slow","title":"Slow database","impact":"minor"}'
```

The `get_status_page`, `list_status_pages` and `list_status_incidents` MCP tools are read only. Publishing incidents is deliberately not exposed to MCP, because it posts public text.

## Limits

- No subscriber notifications (email or webhook); the RSS feed is the push channel.
- Uptime is measured from this control plane, not from several regions, and covers only the time the page has been enabled.
- One page per control plane.

## Related

<CardGroup cols={2}>
<Card title="Observability" href="/observability">

Alerts and metrics that run alongside the status page.

</Card>
<Card title="Domains and ingress" href="/domains-and-ingress">

How a custom status domain is routed and gets a certificate.

</Card>
</CardGroup>

## Automatic incidents from monitors

Monitors with the status link setting open and resolve incidents on the page by themselves. See [Monitors](monitors.md#status-page-link-opt-in). Their timeline entries are labeled "[Automated]".

## Signed webhooks

Admin-created subscribers receive a signed JSON `POST` when a published incident or maintenance changes, or a component is added, renamed or removed. There is no public self-subscribe, so there is no unsubscribe token. Unpublished and internal incidents never produce an event, and the body reuses the public incident serializer, so it carries only what the public page shows.

```bash
levelrail-cli status-page webhooks add --url https://example.com/hooks/status --event incident_opened --event incident_resolved
levelrail-cli status-page webhooks test <id>
levelrail-cli status-page webhooks list
levelrail-cli status-page webhooks rotate|pause|resume|delete <id>
```

The signing secret is generated on the server, stored sealed when a master key exists, and shown once on create and on rotate. Events are `incident_opened`, `incident_updated`, `incident_resolved`, `component_changed`, `maintenance_scheduled`, `maintenance_updated` and `maintenance_completed`. No filter means all events.

Each request has `X-Signature` (`sha256=` plus the hex HMAC SHA-256 of `timestamp + "." + body`), `X-Timestamp` (Unix seconds), `X-Event-Id` and `X-Event-Type`. Reject requests whose timestamp is more than 5 minutes old to stop replays, and dedupe on the event id, which is stable across retries. Any 2xx is success.

Node:

```js
import { createHmac, timingSafeEqual } from 'node:crypto'
function verify(secret, ts, rawBody, sig) {
  if (Math.abs(Date.now() / 1000 - Number(ts)) > 300) return false
  const want = 'sha256=' + createHmac('sha256', secret).update(`${ts}.${rawBody}`).digest('hex')
  return want.length === sig.length && timingSafeEqual(Buffer.from(want), Buffer.from(sig))
}
```

Go:

```go
func verify(secret, ts string, body []byte, sig string) bool {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hmac.Equal([]byte("sha256="+hex.EncodeToString(m.Sum(nil))), []byte(sig))
}
```

Python:

```python
import hmac, hashlib, time

def verify(secret: str, ts: str, body: bytes, sig: str, tolerance=300) -> bool:
    if abs(time.time() - int(ts)) > tolerance:
        return False
    want = "sha256=" + hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(want, sig)
```

While a subscriber is paused, matching events are kept as missed (the newest 200). Resuming sends nothing by itself: the dashboard asks whether to send all of them, only the latest per incident, or none. Incidents unpublished since are left out, and event ids do not change. Events missed before this was added cannot be listed. From the CLI, `levelrail-cli status-page webhooks missed <id>` lists them and `resend <id> [--failed] [--latest|--skip] --yes` acts on them.

Delivery is queued in the database and sent by one worker. Failures retry with exponential backoff; a delivery that uses all its attempts counts toward a failure streak, and the subscriber is paused when the streak reaches the limit. Response bodies are never stored; the delivery log keeps status codes and a truncated error. Targets must be public https hosts. Tuning:

| Variable | Default |
| --- | --- |
| `APP_STATUS_WEBHOOK_MAX_SUBSCRIBERS` | 20 |
| `APP_STATUS_WEBHOOK_TIMEOUT` | 10s |
| `APP_STATUS_WEBHOOK_MAX_ATTEMPTS` | 5 |
| `APP_STATUS_WEBHOOK_BACKOFF_BASE` / `_BACKOFF_MAX` | 30s / 1h |
| `APP_STATUS_WEBHOOK_PAUSE_AFTER` | 10 |
| `APP_STATUS_WEBHOOK_POLL_INTERVAL` | 5s |
| `APP_STATUS_WEBHOOK_LOG_KEEP` | 50 |
| `APP_STATUS_WEBHOOK_ALLOW_HTTP` / `_ALLOW_PRIVATE` | off |
