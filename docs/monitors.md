---
title: "Monitors"
description: "Experimental http, tcp, heartbeat, tls, dns and ping uptime monitors with hourly rollups. Off until the monitors.enabled setting is on."
"og:url": "https://docs.levelrail.com/monitors"
---

<Warning>Monitors are experimental. The API, CLI and storage may change between releases.</Warning>

## Which page do I read?

Use monitors to probe an endpoint, a TCP port or a certificate from the control plane. They are experimental and off by default. To learn whether the whole server is down, use the [off-host heartbeat](/heartbeat), which an outside service watches. [External monitoring](/external-monitoring) compares the two and the public status page.

A monitor probes an endpoint on a schedule from the control plane and records the result. The monitor kinds are `http`, `tcp`, `heartbeat`, `tls` and `api`, with a result history and hourly rollups. A down monitor is reported by the `monitor_down` alert rule. Internal incidents and the status page link are opt-in.

The feature is off by default. Turn it on in Settings, Runtime settings (`monitors.enabled`, seeded by `APP_MONITORS_ENABLED`); it starts and stops without a restart. While it is off, the `/api/v1/monitors` routes answer 404 and no scheduler runs. The `dns` kind passes when the host resolves to at least one allowed address: a name that resolves only to internal addresses is refused and reports `blocked_address` (for private network names, see `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS` in [Upgrading safely](/upgrade-safely#breaking-defaults)), and the `ping` kind sends one ICMP echo over IPv4 (it needs the unprivileged ping socket or a raw socket right on the control plane host). Both use the tcp minimum interval.

## Kinds

- `http`: method (`GET`, `HEAD`, `POST`, `PUT`), optional headers, accepted status codes or ranges (default 200 to 399), an optional `contains` keyword searched in the first bytes of the body, and a timeout. Redirects are not followed unless asked for, up to a server limit.
- `websocket`: a `ws` or `wss` URL, optionally with headers. It passes when the endpoint accepts the upgrade handshake, then closes the connection. A refused upgrade reports `websocket_handshake`. It runs on the control plane only.
- `api`: several HTTP requests in order, for flows such as log in and then call. See [Multi step API checks](#multi-step-api-checks).
- `tcp`: a host and port. The check passes when the connection completes within the timeout.
- `heartbeat`: a cron job pings the monitor instead of the other way round. See [Cron heartbeat](#cron-heartbeat).
- `tls`: a certificate expiry check on a host and port. See [TLS expiry](#tls-expiry).

Header values are stored encrypted with the same secret store as app secrets. They are never returned by the API or the CLI, and results keep only a short failure class such as `timeout` or `status_mismatch`, never a body or header value.

## Reply checks

An `http` monitor can also check the reply itself:

```
levelrail-cli monitors create --name health --kind http --url https://app.example.com/health \
  --json-field status=ok --response-header Cache-Control=no-store --response-header Strict-Transport-Security
```

- `--json-field PATH[=VALUE]` requires a dot path (numbers index arrays) in the JSON body, and optionally that text, number, boolean or `null`. A failure reads `json_field: <path>`. A body that is not JSON reads `json`, and one above `APP_MONITOR_BODY_MAX_BYTES` reads `response_too_large`.
- `--response-header NAME[=VALUE]` requires a reply header, and optionally that exact value. A failure reads `header_check: <name>`.
- Neither the body nor a header value is stored in results. The expected values you enter are part of the monitor definition and are readable, so do not put secrets there.
- Counts are capped by `APP_MONITOR_HEADER_MAX_COUNT`. These checks run on the control plane only and are not included in IaC export.

## Multi step API checks

An `api` monitor runs its steps in order and stops at the first failure. The result names that step, for example `step 2 me: status_mismatch`. The timeout applies to each request, and the whole run must finish within the interval.

Save the steps as `steps.json`:

```json
[
  {
    "name": "login",
    "method": "POST",
    "url": "https://app.example.com/api/login",
    "body": "{\"email\":\"probe@example.com\",\"password\":\"REPLACE\"}",
    "capture": [{ "name": "token", "from": "json", "key": "data.token" }]
  },
  {
    "name": "me",
    "url": "https://app.example.com/api/me",
    "headers": { "Authorization": "Bearer {{token}}" },
    "json": [{ "path": "active", "equals": "true" }]
  }
]
```

```
levelrail-cli monitors create --name login-flow --kind api --steps-file steps.json
levelrail-cli monitors results <id>
```

- `capture` keeps a value from `json` (a dot path, numbers index arrays), a response `header` or a `cookie`. Later steps use it as `{{name}}` in the URL path or query, header values, the body and `equals`. It never sets the scheme, host or port, and it is held in memory for that run only.
- `expect` (status ranges, default 200 to 399), `contains` and `json` checks are optional per step.
- Every step URL goes through the [outbound address guard](#network-safety). Redirects are never followed.
- Header values and bodies are encrypted and never returned. When you edit, leaving `headers` or `body` out keeps what the step of the same name has, but only on the same origin, and adding a new origin needs every value sent again.
- `api` monitors run on the control plane only and are not included in IaC export.

## Cover every domain

`monitors cover` adds one `http` monitor for each public domain that has none:

```
levelrail-cli monitors cover --dry-run
levelrail-cli monitors cover --yes
```

A monitor on the same scheme, host and port counts, whatever its name or path, so running it again adds only what is missing. Without `--yes` it shows the list and asks first. `--interval`, `--timeout` and `--status-link` apply to every monitor it creates.

It skips these and says why: pull request preview domains, automatic addresses, wildcards, domains in maintenance or with an open issue, and domains with no reachable URL. Each other domain is checked once first. One that answers 500 or above, or does not answer, is skipped. One behind a password or answering 4xx is listed with the `monitors create ... --expect` command. Targets refused by the address guard are reported per domain, and it stops at the server's monitor limit and says how many are left. Turn monitors on first, the command does not do it for you.

## Watch new domains

Turn on the `monitors.auto_watch` runtime setting (**Watch new domains**, off by default, seeded by `APP_MONITORS_AUTO_WATCH`) and the control plane adds an `http` monitor for each app domain added afterwards, once it is serving. Uptime monitors must be on. Each one checks every minute with a 5 second timeout.

- Domains that exist when you turn it on are left alone. Use `monitors cover` for those.
- Pull request preview domains, automatic addresses, wildcards, password protected domains and domains with an internal certificate are skipped.
- A domain in maintenance, with an open issue, with no reachable URL or still waiting for its certificate is looked at again later.
- A monitor on the same scheme, host and port counts as covering the domain. A monitor you delete is not recreated.
- It stops at the server's monitor limit and logs a warning. Each monitor it creates is written to the audit log.

## Network safety

Every connection, including redirects, goes through the outbound address guard. Private, loopback and link local addresses are refused unless the control plane has explicitly allowed private outbound targets. A refused target shows as `blocked_address` and is rejected at create time.

A check that reaches this server's own public IP is limited to the ingress ports (80, 443 and the configured ones). Set `APP_OUTBOUND_ALLOW_SERVER_ADDRESS=true` to check other ports on it. The same limit applies to backup targets and exports.

## Check from other nodes

An `http` or `tcp` monitor can run from the control plane (`cp`) and from your nodes, so a network problem next to the control plane does not read as an outage. Pick locations in the monitor form, or repeat `--location`:

```
levelrail-cli monitors create --name "Site" --kind http --url https://example.com/health --location cp --location NODE_ID --location OTHER_NODE_ID
```

Each round is judged by the locations that answer:

- **Down**: more than half of the answering locations fail.
- **Unknown**: half or fewer of the chosen locations answer, even with the control plane filling in. No sample is recorded, so uptime and incidents hold as they were.
- **Up**: anything else.

A location does not answer when its node is offline (`unreachable`), its agent predates this feature (`unsupported`) or the node refuses the target (`refused`). None of these count as down. With two locations both have to answer, and one failure out of two is not a majority, so use three or more.

When node answers are missing and `cp` is not a chosen location, the control plane checks too and its answer counts as one vote. A confirmed down monitor stays down while rounds are unknown. After `monitors.unknown_alert_rounds` unknown rounds in a row (default `5`, seeded by `APP_MONITOR_UNKNOWN_ALERT_ROUNDS`, `0` turns it off) the `monitor_unknown` alert rule fires. Naming the control plane's own node is the same as `cp`. A busy node queues a check until the request deadline.

Choosing a node needs the `root` ability on that node, the same as other node operations. A node applies its own address guard to every connection: loopback, link local and cloud metadata addresses are always refused, and private ranges are refused unless that node sets `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS`. A monitor with request headers runs from the control plane only, so header values never leave it. The node that hosts the control plane is already covered by `cp`.

On each node, `APP_AGENT_MONITOR_PROBE_CONCURRENCY` (default `4`) limits checks running at once and `APP_AGENT_MONITOR_PROBE_MAX_TIMEOUT` (default `30s`) caps one check. `APP_MONITOR_MAX_LOCATIONS` (default `5`) on the control plane limits locations per monitor. Per location results are kept as long as raw results.

## Results

Results are written in batches, with the hourly rollup updated in the same transaction. Raw results are kept for a short window and rollups for much longer. Pruning runs in small batches so it does not hold the database write lock.

```
levelrail-cli monitors create https://example.com/health
levelrail-cli monitors create --name "Site" --kind http --url https://example.com/health
levelrail-cli monitors results mon_1a2b3c4d5e6f7a8b --window 6h
levelrail-cli monitors edit mon_1a2b3c4d5e6f7a8b --url https://example.com/ready --interval 30s
```

To try a check before saving it, run `levelrail-cli monitors test <target>` (it takes the create flags) or use **Test now** in the dashboard (not for heartbeat monitors). The check runs once, nothing is stored and redirects are not followed.

**Recent checks** on a monitor lists the newest checks from the last 24 hours with failures and latency.

## Password protected pages

A monitor that is down with `401` shows two ways out on its page: **Add the password to the check** (username and password, sent as basic auth) or **Count 401 as up**, which proves only that the server answers. The password option is not offered when the monitor already sends other custom headers.

## Settings

All limits are environment variables on the control plane. Durations use Go syntax such as `30s` or `48h`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_MONITORS_ENABLED` | `false` | Seeds the `monitors.enabled` runtime setting |
| `APP_MONITOR_MIN_INTERVAL_HEARTBEAT` | `30s` | Smallest expected heartbeat interval |
| `APP_MONITOR_MIN_INTERVAL_TLS` | `1h` | Smallest TLS check interval |
| `APP_MONITOR_HEARTBEAT_GRACE` | `5m` | Grace added to the interval when a monitor sets none |
| `APP_MONITOR_HEARTBEAT_MAX_GRACE` | `168h` | Largest grace a monitor may set |
| `APP_MONITOR_HEARTBEAT_CHECK_INTERVAL` | `15s` | How often silence is judged |
| `APP_MONITOR_HEARTBEAT_RATE_PER_MINUTE` | `60` | Pings per minute per client address, hits and misses alike |
| `APP_MONITOR_HEARTBEAT_BODY_MAX_BYTES` | `1024` | Ping body cap; the body is discarded |
| `APP_MONITOR_HEARTBEAT_MIN_RESPONSE` | `25ms` | Floor on ping response time so a hit and a miss take about the same time |
| `APP_MONITOR_TLS_WARN_DAYS` | `21` | Degraded under this many days left |
| `APP_MONITOR_TLS_CRIT_DAYS` | `7` | Down under this many days left |
| `APP_MONITOR_CONFIRM_FAILURES` | `2` | Failed checks needed before a suspect monitor is confirmed down |
| `APP_MONITOR_RECOVERY_SUCCESSES` | `2` | Passing checks needed before a recovering monitor is confirmed up |
| `APP_MONITOR_WORKERS` | `4` | Concurrent probes |
| `APP_MONITOR_MIN_INTERVAL_HTTP` | `30s` | Lowest http interval |
| `APP_MONITOR_MIN_INTERVAL_TCP` | `30s` | Lowest tcp interval |
| `APP_MONITOR_MAX_TIMEOUT` | `30s` | Highest per check timeout |
| `APP_MONITOR_MAX_COUNT` | `100` | Monitors per control plane |
| `APP_MONITOR_MAX_LOCATIONS` | `5` | Locations one monitor may run from |
| `APP_MONITOR_BODY_MAX_BYTES` | `65536` | Body bytes searched for `contains` |
| `APP_MONITOR_HEADER_MAX_COUNT` | `16` | Headers per monitor |
| `APP_MONITOR_HEADER_MAX_BYTES` | `4096` | Bytes per header value |
| `APP_MONITOR_API_MAX_STEPS` | `10` | Steps in one `api` monitor |
| `APP_MONITOR_API_BODY_MAX_BYTES` | `8192` | Bytes per step request body |
| `APP_MONITOR_MAX_REDIRECTS` | `5` | Redirect hops when following |
| `APP_MONITOR_FLUSH_INTERVAL` | `5s` | How often results are written |
| `APP_MONITOR_BUFFER_MAX` | `10000` | Results held in memory, oldest dropped first |
| `APP_MONITOR_RAW_RETENTION` | `48h` | Raw result retention |
| `APP_MONITOR_HOUR_RETENTION` | `9600h` | Hourly rollup retention |
| `APP_MONITOR_PRUNE_INTERVAL` | `10m` | How often pruning runs |
| `APP_MONITOR_PRUNE_BATCH` | `1000` | Rows deleted per pruning step |
| `APP_MONITOR_JITTER_PERCENT` | `10` | Start spread as a share of the interval |
| `APP_MONITOR_TICK_INTERVAL` | `1s` | Scheduler resolution |
| `APP_MONITOR_RESULTS_MAX_LIMIT` | `1000` | Most raw results one request returns |
| `APP_INCIDENTS_ENABLED` | `false` | Open internal, unpublished incidents from confirmed monitor outages. Ignored unless `APP_MONITORS_ENABLED` is also true |
| `APP_INCIDENT_FOLD_WINDOW` | `10m` | A new outage folds into an open incident on a shared status component within this window |
| `APP_INCIDENT_REOPEN_WINDOW` | `15m` | A repeat outage of the same monitor reopens a resolved incident within this window |
| `APP_INCIDENT_SWEEP_INTERVAL` | `1m` | How often open incidents are reconciled with live monitor state |
| `APP_INCIDENT_OPEN_MAX` | `200` | Open incident cap, further outages fold into one overflow incident |
| `APP_INCIDENT_QUEUE_MAX` | `256` | Transitions buffered for the opener, extra ones are dropped and the sweep catches up |
| `APP_INCIDENT_UPDATE_BODY_MAX` | `4096` | Byte cap for an internal incident note |
| `APP_INCIDENT_REOPEN_NOTES_PER_HOUR` | `3` | Reopen notes one alert incident gets in an hour; it still reopens past the cap |

## API

- `GET /api/v1/monitors`, `POST /api/v1/monitors`, `DELETE /api/v1/monitors/{id}`
- `POST /api/v1/monitors/test` runs one check without storing it.
- `GET /api/v1/monitors/{id}/results?window=24h&limit=100` returns recent raw results and hourly rollups.

Reading needs read access and changing needs write access on the `monitors` resource. Creating and deleting are recorded in the audit log.

### Internal incidents

When alerting is configured, `GET /api/v1/incidents`, `GET /api/v1/incidents/{id}`, `POST /api/v1/incidents` (promote an alert rule: `{"source":"alert","rule_id":"..."}`), `POST .../ack`, `POST .../resolve` and `POST .../notes` manage them. Otherwise they answer 501. The dashboard shows them on the Incidents page, with the filters kept in the URL. Reading needs the `read:sensitive` ability because timelines carry probe detail; changes need `write` and are audited. `GET /api/v1/status-page/incidents` returns published incidents only, for every caller.

`PUT /api/v1/incidents/{id}/draft` stores the public title, body, and optionally `status`, `impact` (`none`, `minor`, `major`, `critical`) and `component_ids` (existing status page components; omit to keep the stored list). `POST .../publish` is the only way an incident reaches the public page. It needs the `updated_at` you reviewed, answers 409 if the incident changed since, and 422 if the draft title or body is empty. There is no unpublish.

From the CLI:

```
levelrail-cli incidents list [--state triggered|acknowledged|resolved]
levelrail-cli incidents show <id>
levelrail-cli incidents ack <id>
levelrail-cli incidents resolve <id>
levelrail-cli incidents note <id> --body "Rolled back the migration"
levelrail-cli incidents promote <alert-rule-id> [--title "..."]
levelrail-cli incidents draft <id> --title "Elevated errors" --body "We are investigating" --impact major --components web,api
levelrail-cli incidents publish <id>
```

`publish` fetches the incident, refuses an empty draft or an already published incident before sending anything, and sends the `updated_at` it just fetched. Pass `--updated-at` with the value from `show` to refuse if the incident changed after you reviewed it.

### Incidents from critical alerts

Turn on the runtime setting `incidents.from_critical_alerts` (off by default, applies live) to open one internal incident for each critical alert rule that is firing. There is one incident per rule and resource. A silence or maintenance window stops it from opening, and so does a failure to read them (the next check retries).

When the alert resolves, the incident gets an automatic note and is resolved. If a person resolves it while the alert is still firing, it stays resolved. A rule that fires again shortly after reopens the same incident. `incidents.alert_max_per_hour` (default 10) and `APP_INCIDENT_OPEN_MAX` bound how many are created. The check runs every `APP_INCIDENT_SWEEP_INTERVAL`.

Nothing is published without a person. An incident about one app is visible only to callers who can read that app. Incidents about platform alerts need platform alert visibility.

### Postmortems

A resolved incident can carry one structured postmortem: summary, impact, root cause, resolution and action items, plus the impact window and the alerts that fired.

- `POST /api/v1/incidents/{id}/postmortem/draft` creates the draft. The impact window runs from the earliest recorded outage to the resolve time, and the alert list holds the alert rule or monitors already recorded on the incident. Running it again refreshes those two and keeps the text. It answers 409 until the incident is resolved.
- `PUT /api/v1/incidents/{id}/postmortem` edits `summary`, `impact`, `root_cause`, `resolution` and `action_items`. Only the fields you send change, so two people editing different fields do not overwrite each other. Control characters (other than newline and tab) and bidi override characters answer 400.
- `POST /api/v1/incidents/{id}/postmortem/publish` needs a summary and a root cause (422 otherwise). Publishing is final: every later edit, draft or publish answers 409, also when two requests race. An incident with a published postmortem is skipped by retention cleanup, and deleting it answers 409.
- `GET /api/v1/incidents/{id}/postmortem` reads it (404 when there is none yet).

Access matches the rest of the incident API: reading needs `read:sensitive`, writing needs `write`, and writes are audited. `APP_INCIDENT_POSTMORTEM_FIELD_MAX` (default 8000 bytes) caps each text field and action item, and `APP_INCIDENT_POSTMORTEM_ACTION_ITEMS_MAX` (default 50) caps the list, and `APP_INCIDENT_POSTMORTEM_BODY_MAX` (default 1 MiB) caps one edit request (413 above it). All three are runtime settings and apply live. Every write answers 409 until the incident is resolved. The dashboard shows the postmortem under a resolved incident and renders every field as plain text.

```
levelrail-cli incidents postmortem draft <id>
levelrail-cli incidents postmortem edit <id> --summary "Pool exhausted" --root-cause "Pool size too low" --action-item "Raise pool to 50"
levelrail-cli incidents postmortem publish <id>
```

## Status page link (opt-in)

A monitor can open a public status page incident while it is confirmed down and resolve it on recovery. It is off by default, so existing monitors do not change.

- Turn it on with the "Open status page incidents" checkbox, `levelrail-cli monitors create --status-link`, or `levelrail-cli monitors edit <id> --status-link`. The API field is `status_link` (`PATCH /api/v1/monitors/{id}`).
- The incident lists the status page components of kind monitor that target this monitor, with the impact from `APP_MONITOR_LINK_IMPACT` (minor or major, default major). Add the monitor as a component to see its state change.
- One incident per outage: a repeated down never opens a second one, and a monitor that flaps back inside the recovery period keeps the same incident.
- Confirmation: `APP_MONITOR_LINK_CONFIRM_FAILURES` (default 1) failed checks, or `--link-confirm` per monitor. Recovery: `APP_MONITOR_LINK_RECOVERY_PERIOD` (default 2m) of continuous health, or `--link-recovery` per monitor. `APP_MONITOR_LINK_SWEEP_INTERVAL` (default 30s) sets how often both are re-evaluated.
- No incident opens while an active silence or maintenance window covers the monitor, or while an operator incident is already open on its component.
- Timeline entries are written by `system` and start with "[Automated]". Open and resolve write audit rows (`monitor_incident.opened`, `monitor_incident.resolved`).
- Alert channels are notified by the existing `monitor_down` rule, unchanged. That rule is a critical default, added when monitors are enabled, at boot or from runtime settings.

## Cron heartbeat

A `heartbeat` monitor has an expected `interval` and a `grace` period (default `APP_MONITOR_HEARTBEAT_GRACE`). Creating it returns a secret ping path once; only its SHA-256 hash is stored.

```sh
levelrail-cli monitors create --name nightly-backup --kind heartbeat --interval 24h --grace 10m
# in the job:
curl -fsS -m 10 --retry 3 https://cp.example.com/api/v1/heartbeat/<token>
```

- `GET` or `POST /api/v1/heartbeat/<token>`: success. Marks the monitor up at once.
- `/start` before the job: counts as alive, so a long job is not late. It does not clear a failure.
- `/fail` after a failed job: marks the monitor down at once with reason `job_failed`.
- No ping within interval plus grace: down with reason `heartbeat_missed`. The next ping brings it back up.

The route needs no auth header. It answers `204`, or `404` for any unknown token, wrong monitor kind, disabled monitor or unknown suffix, after a minimum response time. Requests are rate limited per client address and bodies are capped. Rotate a leaked URL with `levelrail-cli monitors rotate-token <id>` or `POST /api/v1/monitors/{id}/rotate-token`; the old URL stops working at once. The dashboard shows a copyable curl line when the monitor is created.

A Sentry SDK cron check-in reaches a heartbeat monitor named `<app>/<slug>` only when that monitor sets `sdk_check_ins: true` (API field on create and `PATCH`, off by default). The DSN key ships to browsers, so turn it on only for monitors where that is acceptable. A check-in for a monitor without it is ignored and logged as a warning, so set `--sdk-check-ins` on monitors that relied on SDK check-ins before.

Heartbeats feed the same status page link and `monitor_down` alert rule as the other kinds.

## TLS expiry

A `tls` monitor connects to `host:port` (default 443), verifies the chain against the system roots and reports the whole days left in the result code. Under the warning threshold it is `degraded` (still up, reason `cert_expiring`); under the critical threshold it is down (`cert_expiring_critical`). An untrusted or mismatched chain is down with `cert_invalid`, an expired one with `cert_expired`; verification is never skipped. Per-monitor `warn_days` and `crit_days` override `APP_MONITOR_TLS_WARN_DAYS` and `APP_MONITOR_TLS_CRIT_DAYS`. The target goes through the same address guard as `tcp`, so internal hosts are refused unless the private-address opt-in is set.

```sh
levelrail-cli monitors create --name site-cert --kind tls --host example.com --interval 24h --warn-days 30 --crit-days 10
```

## Pause and resume

`PATCH /api/v1/monitors/{id}` accepts `{"enabled": false}` to pause a monitor and `{"enabled": true}` to resume it. A paused monitor is not probed and the schedule changes at once. Fields left out of the body are unchanged.

A monitor that stays paused for more than 7 days shows up as a needs attention item (`schedules.paused_monitor_days` runtime setting).

## Stopped and sleeping apps

An `http`, `tcp` or `tls` monitor whose host is a domain of a stopped or [sleeping](sleep-when-idle.md) app is not probed. Its state is `app_stopped` or `app_asleep`, any open down state and linked incident clear without paging, and checks resume by themselves when the app starts or wakes. A status page component that follows it shows maintenance while stopped and operational while asleep. `dns`, `ping` and `heartbeat` monitors, and hosts that are not an app domain, are checked as before. If the app's state cannot be read, the monitor is probed.

Checks sent from the control plane to an app's domain are not counted as traffic, so they do not keep a sleep-enabled app awake or wake it. Each request carries a one-time mark that only the control plane can issue, and it is removed before the request reaches the app. Checks from other nodes, `tcp` checks of a published port and outside uptime services count as ordinary traffic, apart from the [ignored paths](sleep-when-idle.md).
