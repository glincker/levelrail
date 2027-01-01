---
title: "Sleep when idle"
description: "Idle apps stop using CPU and, by default, memory, then wake on the next request. Turn it on per app from the dashboard, CLI or an AI agent."
"og:url": "https://docs.levelrail.com/sleep-when-idle"
---

Run more apps on the same server. An app with no requests for the time you
choose stops and, in the default [deep mode](#deep-and-nap), uses no memory or
CPU. The next request to its domain starts it again.

## What you get

- Fast wakes: about 1.2 s for a single app and about 1.7 s for a two service
  stack, measured on a 2 vCPU host with nginx class images.
- Measured savings: the memory and CPU each app used before it slept, times the
  time asleep.
- [Cached pages](#serve-cached-pages-while-asleep) answer while the app stays
  asleep.
- Sign-in rules apply before a wake, so a refused request does not start the app.
- Your choice, per app: sleep is off until you turn it on, and an upgrade never
  puts an existing app to sleep.

## Turn it on

<Tabs>
<Tab title="Dashboard">

1. Open the app, then **Resources**.
2. On the **Sleep when idle** card, choose **Turn on sleep when idle**.
3. Pick a time under **Sleep after idle for**. Start with 30 minutes.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps sleep enable web --after 30m
levelrail-cli apps sleep status web
```

</Tab>
<Tab title="AI agent">

Ask your agent, for example: "Turn on sleep when idle for web after 30 minutes."

It uses the MCP tools `get_app_sleep` (state, suggestion, history) and
`set_app_sleep` (`enable`, `disable`, `now`, `wake`). The second needs the
`deploy` ability. See [MCP](/mcp).

</Tab>
</Tabs>

If sleep cannot be turned on, the card and the CLI list what blocks it and the
fix. See [What blocks sleep](#limits).

## What you see

<img src="/assets/screenshots/app-sleep-light.png" alt="App Sleep tab for a sleeping app, with savings, wake time and history" className="block dark:hidden" />
<img src="/assets/screenshots/app-sleep.png" alt="App Sleep tab for a sleeping app, with savings, wake time and history" className="hidden dark:block" />

- An **Asleep** badge in the apps list.
- On the app's **Resources** tab: the Sleep when idle card with its state, the
  last request, when it sleeps next, how long it usually takes to wake, and
  **Sleep now** or **Wake now**.
- On the app's **Overview**: a Sleep history card with asleep and awake runs.
- Under **Usage details** on the dashboard: the **Sleeping apps** card.

<span id="dashboard" />

## How it works

- A check runs every minute. An app sleeps only when, for the whole idle time
  you chose (5 minutes to 7 days by default, see Tuning), it had no real request, no network traffic
  above a small floor, and no open connection. The window starts at the later
  of turning sleep on, the last wake, and when the control plane began
  watching, so a control plane restart never sleeps an app on missing data.
- Real requests come from the same per-app request metrics the dashboard
  charts use, minus the ignored paths (see below). Network traffic comes from
  the container's own network counters, sampled every 15 seconds.
- Once every check above agrees, the active sleep policy gets the last word:
  it sees the idle time, recent request count, wake history and the hour, and
  answers sleep or stay with a reason. The built-in policy sleeps on idle time
  alone. A pluggable decider can replace it; if it errors, the app stays awake.
- An app never sleeps while a deploy, build or rollback for it is running, and
  not within 5 minutes after any wake, so it cannot flap.
- Sleeping stops the app the same way **Stop** does. Its settings, domains,
  secrets and volumes stay.
- Before any container stops, the app's domains switch to the wake route. A
  request that arrives while the app is falling asleep waits for the stop to
  finish and then wakes it. If the ingress does not confirm the switch within
  the runtime setting `appsleep.route_wait`, the app goes to sleep anyway.
- While asleep, the first request to a domain starts the app, so the first
  visitor waits for the cold start. A browser page load waits and then loads,
  see [Page loads while waking](#page-loads-while-waking).
- In deep mode, sleeping removes the app's containers, and a wake creates new
  ones from the same release. The time follows how long your app takes to boot, and anything
  written inside a container outside a volume is gone. Levelrail measures every
  wake and shows the figure per app, see [Wake time](#wake-time).
- A wake of a release whose deploy fully succeeded serves as soon as readiness
  passes. A new image, a redeploy, changed settings, variables, secrets or files,
  or a crash right after a wake, makes the next start a normal deploy again.
- Such a wake is not a deploy: pre-deploy and post-deploy commands do not run,
  and no deploy record is written.
- Opening an app in the dashboard does not wake it. Use **Wake now**.
- Starting the app by hand clears the sleeping state. Turning sleep off wakes
  the app first.

## Deep and nap

Each app picks how it sleeps. The default is deep.

| Mode | What sleeping does | Wake | While asleep |
| --- | --- | --- | --- |
| Deep | Removes the containers; a wake creates new ones | As long as your app takes to boot | No memory, no CPU |
| Nap | Pauses the containers; a wake resumes them | Almost instantly | No CPU; keeps its memory unless the host has swap |

Change it on the app's Sleep tab (**Sleep mode**), with
`levelrail-cli apps sleep enable web --after 30m --mode nap`, or with
`mode: "nap"` in the API. Switching back to deep ends a nap at once, which frees
the memory while the app stays asleep.

Other apps that call a napping app over the private network do not get a quick
connection error: the call hangs until the caller's own timeout. Use deep sleep,
or set short timeouts, where that matters.

A nap keeps processes, open files and anything written inside the container.
Connections the app held open (to a database, say) may have timed out by the
time it resumes, so it must reconnect on its own.

### Releasing memory while napping

After the pause, the app's memory is moved to swap, so a napping app holds little
RAM. **This needs swap on the host.** Levelrail never creates or changes swap.

It happens only when all of these are true, otherwise the nap works as before and
keeps its memory:

- the app runs on the control plane's own Linux server
- the server has active swap and cgroup v2
- Levelrail may write to the container's cgroup (`memory.reclaim`)

The installed service keeps cgroups read-only (`ProtectControlGroups=yes`), so
naps keep their memory until you allow it. This loosens that protection:

```bash
sudo mkdir -p /etc/systemd/system/levelrail.service.d
printf '[Service]\nProtectControlGroups=no\n' | sudo tee /etc/systemd/system/levelrail.service.d/nap-reclaim.conf
sudo systemctl daemon-reload && sudo systemctl restart levelrail
```

When the host cannot do it, the Sleep tab and `apps sleep status` show a
warning that says why. Memory is released in steps
(`appsleep.nap_reclaim_chunk_mb`, 64 by default), and a wake stops the release.

Waking stays quick because memory comes back from swap as the app touches it, so
the first heavy request after a nap can be slower. Savings count only the memory
measured as freed (before minus after); with nothing measured a nap shows as
unknown. Turn it off for the instance with the
[runtime setting](/runtime-settings#deploys) `appsleep.nap_reclaim`; it applies
to the next nap.

Nap is only used where it is safe. These sleep deep even with nap chosen:

- apps on a remote server, or on a server running Podman
- apps spread across several servers
- apps with a pinned or published host port or a TCP stream (a paused container
  would keep the port, so [port wake](#port-wake) could not listen)
- apps with sidecars or an egress policy, and run to completion apps
- apps with variable changes still waiting for a restart

A nap ends and the containers are replaced when the image, settings, variables,
secrets or files change, when you **Stop** or delete the app, when a spend cap
stops it, or when the server or Docker restarts under it. The next wake is then
an ordinary deep wake. Background workers are stopped in both modes.

In a stack, each service uses its own mode. A service without sleep settings of
its own follows the service that went to sleep. A service that cannot nap sleeps
deep on its own.

## Page loads while waking

Each app chooses whether a visitor ever sees the waking page (**Waking screen**
on the Sleep tab). It applies to the next request, with no restart.

| Waking screen | While the app wakes |
| --- | --- |
| Auto (default) | A browser page load waits if past wakes were fast enough, otherwise it gets the waking page |
| Never | A browser page load waits for the real app; other requests wait briefly. A failed or timed out wake shows the waking page or an error |
| Always | A browser page load gets the waking page at once |

A held request waits for the app, then the client is redirected (`307`) to the
same address, which keeps the method and body. Callers must follow redirects.

In **Auto**:

- Only browser page loads wait: `GET` or `HEAD` navigations. Scripts, `fetch`
  calls, bots and form posts are answered at once, unless function mode is on.
- A page load waits when the app's past wakes (p95) fit the page hold budget, 15
  seconds by default, and never longer. An app with no wake history yet is held
  up to the same budget.
- A slower app, a wake that runs past the budget, or more than 20 page loads
  waiting for one app gets the "Waking up" page that retries on its own.
- Change both limits for the instance with the
  [runtime settings](/runtime-settings#deploys) `appsleep.page_hold_budget` and
  `appsleep.page_max_waiters`.

In **Never**:

- A browser page load waits up to the app's
  [hold limit](#hold-limit-and-the-waking-page), with up to
  `appsleep.max_waiters` (200 by default) waiting at once per app.
- Anything else (scripts, bots, form posts) waits at most the page hold budget,
  with up to `appsleep.never_max_waiters` (20 by default) at once per app. For
  callers that need the full hold limit, turn on function mode.
- A request past either limit still wakes the app and gets a 503 with
  `Retry-After`.
- A visitor who leaves while waiting changes nothing: the app keeps starting.

Sign-in, WAF and rate limit checks always run first, and
[cached pages](#serve-cached-pages-while-asleep) still answer without a wake.

```bash
levelrail-cli apps sleep enable web --after 30m --waking-screen never
```

In the API send `waking_screen`: `auto`, `never` or `always`. The older
`hold_page_loads` field still works: `false` means `always`.

The Sleep tab also has two presets that set the sleep mode and the waking screen
together: **Production app** (nap, never) and **Internal app** (deep, always).

**Function mode** (`apps sleep enable --hold`) is for API callers: requests wait
and the app gets function limits. See [Functions](/functions). With the waking
screen on Always, browser page loads still get the waking page.

## Serve cached pages while asleep

Turn on [response caching](/cdn-and-caching) for the domain. While the app
sleeps, a visitor who asks for a stored page gets it at once and the app stays
asleep. Anything else wakes the app as usual.

- Only `GET` pages (and `HEAD` for them) that are still fresh, or inside the
  rule's `stale_if_error_seconds` window. The `X-Cache` header says `HIT` or `STALE`.
- Never pages that set cookies or are `private` or `no-store`, never requests
  with a cookie or `Authorization`, and no rule that caches with cookies.
- Hosts with sign in, an auth gate, WAF, a rate limit or abuse defense never
  answer from the cache. Those checks run before the wake, so a refused request
  does not start the app. Redirects, geo rules, shield and header rules also
  stay in front.
- Changing any of those drops the host's cached pages before the change is
  confirmed.
- The cache is held in memory. After a control plane restart the first request
  for a page wakes the app.

## Multi-service apps (stacks)

The services of one multi-service app (a compose app or `app.yaml` with several
services) sleep and wake as one unit. Only apps that have sleep enabled are
affected. Installs that already used sleep before upgrading keep sleeping
service by service. Change it any time, with no restart:

```
levelrail-cli settings runtime set sleep.stack true
levelrail-cli settings runtime set sleep.stack false
```

When services sleep one by one, a service that others depend on (`depends_on`)
stays awake while any of them is awake, and waking one of them wakes it first.

- One idle clock: a request, network traffic, an open connection or a running
  deploy on any service keeps the whole stack awake.
- Sleeping stops every service, dependents first.
- Waking starts them in `depends_on` order (database, then API, then web), and
  visitors see the "Waking up" page until the entry service is ready.
- A service without its own sleep setting still joins the stack and counts
  toward its idle clock.
- History and measured savings are recorded for every service.
- Every service with a domain answers with the wake route while the stack
  sleeps, including one without its own sleep setting, and a request to it
  wakes the stack.

## Wake time

Every wake is timed from the moment the request arrives to the first ready
signal (the app passed its readiness check). When held requests are let go, that
moment is recorded too. The newest 50 timed wakes per app feed the figures, so
they follow the app as it changes.

- The app's Sleep when idle card, the Sleeping apps card and
  `apps sleep status` show "Usually wakes in about 4.2 s (p95 9.1 s)".
- With no timed wake yet they say so plainly ("No wakes measured yet"). No number
  is guessed.
- `apps sleep list` has a USUALLY WAKES column, `apps sleep history` ends with a
  wake time line.
- The API returns `wake_timing` with `samples`, `ready_last_ms`, `ready_p50_ms`,
  `ready_p95_ms` and the same three `released_*` figures, on the sleep resource,
  the history response and each app of `GET /api/v1/sleep`.
- Each wake is also split in two: `app_ready_p50_ms` (request to the app
  reporting ready) and `route_p50_ms` (from there to the updated route). History
  events carry `app_ready_ms` and `route_ms`.

### Hold limit and the waking page

How long a request is held while its app wakes follows the app's own p95 wake
time: p95 times a headroom factor, never below the floor and never above the cap.
With no history the default hold applies. A request that arrives while a wake is
already running is held for what is left of the same window, not turned away.

When the hold limit passes (or holding does not apply), the visitor gets the waking page
instead of a bare 502 or 504:

- Browsers (`Accept: text/html`) get a 503 page titled "Waking up" with the
  platform brand, the typical wake time when known, and a meta refresh, so it
  reloads on its own.
- API clients (`Accept: application/json`) get a 503 with
  `{"error":"app is waking up","retry_after_seconds":N}`; everything else gets a
  plain text 503.
- All of them carry `Retry-After` (half the typical wake, 1 to 10 seconds, 3 with
  no history) and `Cache-Control: no-store`.

While an app wakes, its readiness is probed every
`APP_SLEEP_WAKE_PROBE_INTERVAL` (250 ms by default) instead of the app's own
interval, and held requests are released on the first ready signal. The normal
interval applies again afterwards.

## Running many apps on a small server

Memory is the limit on a small VPS, and most side projects are idle most of
the time. With deep sleep, an app that nobody visits holds no memory, so the
box only needs room for the apps in use at once, plus the platform itself.

- Savings are measured, not guessed: memory and CPU are averaged over the
  minutes before each sleep (setting `appsleep.usage_window_minutes`, default
  5) and multiplied by the time asleep. With no sample they show as unknown.
- Start with 30 minutes. Shorter saves more memory but makes more visitors
  wait for a cold start.
- The dashboard's Usage details shows how many apps are asleep and how much
  memory that frees. The apps list marks each sleeping app with an Asleep
  badge.

## Ignored paths

Health checks and uptime monitors must not keep an app awake. These routes
never count as traffic: `/health`, `/healthz`, `/ready`, `/readyz`, `/livez`,
`/ping`, `/status`, `/up`, the app's readiness and liveness probe paths, and any
path you add with `--ignore-path /metrics` (repeatable) or `ignore_paths` in the
API. Requests are matched on the route as the metrics store keeps it (ids
collapsed, three segments deep). If route counting is off
(`APP_REQUEST_ROUTES=off`) probes cannot be told apart and every request counts.

## Platform checks and crawlers

Reachability, go-live and uptime checks run by this server are not counted as
traffic and never wake an app; a sleeping app answers them `200 asleep`. On a
route without basic auth or an auth gate, a sleeping app also answers
`/robots.txt` and gives 404 for `/favicon.ico` without waking. Uptime monitors on a
sleeping app's domain [are not probed](monitors.md#stopped-and-sleeping-apps); one
that reaches the app another way and looks for a keyword fails while it sleeps.

## Port wake

An app that pins a host port (a Grafana template on `3000`, say) is reached
without the ingress, so a request could never wake it. Port wake fixes that:
while the app sleeps, Levelrail listens on the app's own pinned port, on exactly
the interface the app's exposure setting uses (a private app stays on
`127.0.0.1`, it is never widened). The first connection is held, the app is
woken, and once it answers the connection is handed to it. Connections that
arrive in the first quarter second are held too, so a burst becomes one start.
Docker needs the port to publish it, so Levelrail lets go of it just before the
start; a connection in that short gap is refused and the client retries.

Port wake is on by default for a sleep-enabled app that pins a port. Turn it off
with `--no-port-wake`. It applies only to apps on the control plane's own
server, to ports 1024 and up, and over TCP.

<span id="limits" />

## What blocks sleep

Sleep cannot be turned on while any blocker below applies. The API answers 409
with the list, `apps sleep enable` prints it with the fix, and
`apps sleep status` shows the same list before you try.

| Blocker | Why | Fix |
| --- | --- | --- |
| `pinned_port` | A pinned host port bypasses the ingress, and port wake is off or unavailable (remote server, port below 1024) | `apps sleep enable <app> --port-wake`, or unpin the port: `apps exposure <app> --mode proxied` |
| `port_wake_port_in_use` | Another process on the server holds the pinned port while the app sleeps | Stop that process, or unpin the port |
| `database` | A managed database holds state other apps depend on | None, databases never sleep |
| `node_unschedulable` | The app's server is cordoned or drained, so a sleeping app could not be started again | Uncordon the server |
| `canary_target` | A canary release is running | Finish or cancel the canary |

These do not block, but they are shown as warnings because they change what
"idle" can see:

- `no_domain`: no ingress request will ever be seen, only network activity.
- `direct_traffic_only`: pinned port or TCP stream traffic is judged by network
  activity and open connections only.
- `background_work_invisible`: cron jobs and queue workers make no requests. A
  job that works offline for the whole idle time can be stopped.
- `dependency_of_other_apps`: other services of the same app depend on this one.
  It stays awake while they are, unless the whole stack sleeps together.
- `trial_deployment`, `multiple_replicas`, `stateful_image`, `last_wake_failed`.

Apps with a deploy freeze or in a protected environment sleep and wake like
any other app, since neither changes what runs.

### Example: a template app with a pinned port

```
$ levelrail-cli apps sleep status grafana
sleep: off
eligible: true
warning: Direct port or TCP traffic: Connections that skip the ingress are only noticed ...
port wake: supported=true active=false ports=[3000]

$ levelrail-cli apps sleep enable grafana --after 30m --ignore-path /api/health
sleep:   after 30 minutes idle
```

With port wake off, the same command is refused:

```
$ levelrail-cli apps sleep enable grafana --after 30m --no-port-wake
Error: sleep when idle cannot be turned on:
  - Pinned host port needs port wake: Traffic on host port 3000 bypasses the ingress ...
    fix: Turn on port wake
```

`apps sleep status` also prints `held awake by: <app>: <signal>` while a stack member or
signal is keeping the app awake. The API carries it as `activity.held_by`, omitted when empty.

### Tuning

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_SLEEP_NETWORK_FLOOR_BYTES_PER_MIN` | `4096` | Container traffic (in plus out) below this per minute counts as idle, so keepalives and probes do not hold an app awake |
| `APP_SLEEP_WAKE_COOLDOWN` | `5m` | No sleep this soon after a wake |
| `APP_SLEEP_IDLE_MIN_MINUTES` | `5` | Shortest idle time that can be set |
| `APP_SLEEP_IDLE_MAX_MINUTES` | `10080` | Longest idle time that can be set (7 days) |
| `APP_SLEEP_IDLE_DEFAULT_MINUTES` | `30` | Idle time used when sleep is turned on without one |
| `APP_SLEEP_HOLD_MIN` | `10s` | Shortest a request is held while its app wakes |
| `APP_SLEEP_HOLD_MAX` | `120s` | Longest a request is held while its app wakes |
| `APP_SLEEP_HOLD_DEFAULT` | `30s` | Hold limit for an app with no wake history |
| `APP_SLEEP_HOLD_HEADROOM` | `1.5` | Hold limit is the app's p95 wake times this factor (at least 1) |
| `APP_SLEEP_WAKE_PROBE_INTERVAL` | `250ms` | Readiness probe interval while an app wakes |
| `APP_SLEEP_ROUTE_WAIT` | `10s` | Seeds `appsleep.route_wait`: the longest a sleep waits for the wake route before stopping the app anyway. Change it live with `settings runtime set` |
| `APP_SLEEP_PORT_WAKE_TIMEOUT` | `30s` | How long a held port connection waits for the app |
| `APP_SLEEP_PORT_WAKE_COLLECT` | `250ms` | How long the port stays open after the first connection to hold a burst |
| `APP_SLEEP_PORT_WAKE_RETRY` | `2s` | How often a missing port wake listener is retried |
| `APP_SLEEP_PORT_WAKE_MIN_PORT` | `1024` | Lowest port port wake will bind |

A failed port wake (the app never became ready, or could not be started) is
recorded as a `wake_failed` event with the reason, shown as a `last_wake_failed`
warning, and cleared by the next successful wake. It does not retry in a loop:
the next attempt is the next connection.

## Related reports

- [Wake ahead report](/wake-ahead): whether visits repeat at the same times. Its settings are the `APP_WAKE_AHEAD_*` variables in [environment variables](/environment-variables#wake-ahead-report).
- [Reclaimable memory report](/reclaimable-memory): which idle apps could give memory back.

<span id="cli" />

## More CLI commands

```
levelrail-cli apps sleep enable web --after 30m
levelrail-cli apps sleep enable web --after 30m --mode nap
levelrail-cli apps sleep enable grafana --after 30m --port-wake --ignore-path /api/health
levelrail-cli apps sleep status web
levelrail-cli apps sleep history web --since 7d --limit 50
levelrail-cli apps sleep suggest web --json
levelrail-cli apps sleep list
levelrail-cli apps sleep wake web
levelrail-cli apps sleep disable web
```

`apps sleep suggest` says whether an app with sleep off sat idle long enough to
be worth sleeping, and prints the command that turns it on.

MCP clients use `get_app_sleep` (state, suggestion, history) and
`set_app_sleep` (enable, disable, sleep now, wake). The second needs the
`deploy` ability.

## Sleep history

Every sleep and wake is recorded, so you can see what was asleep when, and why.
Each event has a kind (`slept`, `woke`, `enabled`, `disabled`, `wake_failed`),
the time, a reason and who caused it (a user, a token, or `system`).

`apps sleep status` and the history card also show sleeps per day and the wake
time p50 and p95 over the recorded wakes.

| Reason | Meaning |
| --- | --- |
| `idle_timeout` | The idle time passed with no requests |
| `manual` | Someone ran sleep now, wake, or turned sleep off while asleep |
| `request` | A request to the app's domain woke it |
| `port` | A connection to the app's pinned host port woke it |
| `api` | Enabled, disabled, or the app was started outside sleep when idle |
| `stack` | Woken together with another service of the same app |
| `schedule`, `deploy` | Reserved for scheduled and deploy-triggered wakes |

A wake caused by a request also stores the request path and a coarse source:
the host that was asked for, or `health probe` or `bot` when the request looks
automated. Client addresses are never stored. A `woke` event carries how long
the app had slept and, once the app is healthy, how long the wake took. If the
app does not become healthy within its hold limit (see Wake time) a `wake_failed` event records it.

`levelrail-cli apps sleep status` also prints when the app last slept and woke
and how long it was asleep in the last 7 days. `apps sleep list` adds a SINCE
and a LAST WOKE column.

`GET /api/v1/apps/{name}/sleep/history?since=7d&limit=100` returns the events
plus totals: asleep seconds over 7 and 30 days, wakes in 7 days, average and
95th percentile wake latency, last slept and woke, and `savings_7d` and
`savings_30d`: `asleep_seconds`, `measured_seconds`, `memory_gib_hours` and
`cpu_core_hours`, null when nothing was measured.
`GET /api/v1/sleep/overview` lists the apps asleep now with their start time and
the apps that slept the most in the last 7 days. Both need the `read` ability.

A failed wake adds one `Wake failed` entry to the app's activity timeline and
makes the [app unhealthy alert](/alerts) fire on your notification channels.
Retries do not repeat either one. Both reset once the app wakes healthy; the
alert also clears when sleep is turned off, or after 24 hours
(`APP_SLEEP_WAKE_ALERT_WINDOW`).

Slept and woke also appear in the app's activity timeline. History keeps the
newest 500 events per app; set `APP_SLEEP_EVENTS_KEEP` to change that.

## API

`GET` and `PUT /api/v1/apps/{name}/sleep` and `POST /api/v1/apps/{name}/sleep/wake`.
`GET` returns the setting plus `wake_timing`, `idle_limits` (the allowed and default idle minutes on this server), `blockers`, `warnings` (each with a `code`, `title`,
`detail` and an optional `fix` naming the API call), `eligible`, `settings`
(`idle_minutes`, `hold_requests`, `hold_page_loads`, `waking_screen`, `mode`, `ignore_paths`, `port_wake`), `port_wake`,
`activity` (last request and network activity, open connections, idle seconds,
`will_sleep_at`), `cold_start_ms_p50`, `awake_since`, `measured_memory_bytes`,
`measured_cpu_percent`, `savings_7d` and `savings_30d`
(`estimated_memory_freed_bytes` is deprecated and mirrors `measured_memory_bytes`). Add
`?include=suggestion` to learn whether an app with sleep off sat idle for the
whole advisor idle window (`advisor.idle_hours`). The app overview and
`apps sleep status` show that suggestion; nothing is turned on by itself.
`PUT` takes `idle_minutes` and optionally `hold_requests`, `waking_screen`, `hold_page_loads`,
`mode` (`deep` or `nap`), `ignore_paths` and `port_wake`, and answers 409 with `blockers` when sleep cannot be turned on. `GET /api/v1/apps/sleep/overview`
summarises every app that has sleep on or could. `PUT` and the wake route need
the `deploy` ability, `GET` needs `read`. See the
[API reference](/api-reference).

## Troubleshooting

<AccordionGroup>
<Accordion title="Turning sleep on returns an error">

**Likely cause:** A blocker applies. The most common is a pinned host port with port wake off or unavailable. The API answers 409 and lists every blocker with its fix.

**How to confirm:** `levelrail-cli apps sleep status <name>` lists the blockers and the command that fixes each. The Sleep when idle card on the app's Resources tab shows the same list.

**Fix:** Run the fix it prints: `levelrail-cli apps sleep enable <name> --port-wake`, or unpin the host port and route the app through a domain.

</Accordion>
<Accordion title="Sleep now says to turn sleep on first, or that the app is already stopped">

**Likely cause:** `apps sleep now` and the Sleep now button need sleep to be enabled for the app, and an app you stopped by hand cannot be put to sleep. Both answer 409.

**How to confirm:** `levelrail-cli apps sleep status <name>` shows whether sleep is on and whether the app is asleep.

**Fix:** Run `levelrail-cli apps sleep enable <name> --after 30m` first, or start the app and try again.

</Accordion>
<Accordion title="A request to a sleeping app returns 503">

**Likely cause:** This is the waking response, by design. A browser page load normally waits instead; it sees this only when the wake is slower than the hold limit or the waking screen is on Always. Scripts and API clients get a plain or JSON 503 with a `Retry-After` header and must retry themselves.

**How to confirm:** `levelrail-cli apps sleep status <name>` reports the app as asleep before the request, and shows how long its wakes usually take.

**Fix:** Set the waking screen to Never, or for callers that cannot retry turn on function mode: `levelrail-cli apps sleep enable <name> --after 30m --hold`. The request then waits for the app (up to its adaptive hold limit) and gets one `307` redirect back to the same URL once it is ready, so the client must follow redirects (`curl -L`, and most HTTP libraries do for GET).

</Accordion>
<Accordion title="Nap is on but the app still frees its memory and cold starts">

**Likely cause:** The app is one that [sleeps deep anyway](#deep-and-nap), or its nap ended because something changed or the server restarted.

**How to confirm:** The control plane log has a line "nap fell back to deep sleep" with the reason.

**Fix:** Remove what blocks the nap, or leave the app on deep sleep. The next sleep tries to nap again.

</Accordion>
<Accordion title="The app sleeps while people are using it">

**Likely cause:** Activity is judged from ingress requests, container network traffic above the floor, and open connections to pinned ports. A client that keeps a quiet connection to another port, traffic from other apps over the internal network, and offline background jobs are not seen.

**How to confirm:** `levelrail-cli apps sleep status <name>` shows the last request, the last network activity, and the open connections. A flat zero request rate on the Metrics tab while the app is busy means the traffic is not coming through the ingress.

**Fix:** Lower `APP_SLEEP_NETWORK_FLOOR_BYTES_PER_MIN` if real but light traffic is below the floor, declare the calling service with `depends_on`, or turn sleep off (`levelrail-cli apps sleep disable <name>`).

</Accordion>
<Accordion title="The app wakes but requests still fail">

**Likely cause:** The app did not become ready in time. Hold mode waits up to the app's hold limit (its p95 wake times 1.5, between 10 and 120 seconds), after which the visitor gets the waking page again while the start continues.

**How to confirm:** `levelrail-cli apps logs <name>` shows the app's startup output. The Deploys tab shows its readiness condition.

**Fix:** Fix whatever slows or breaks startup (a migration on boot, a missing variable). Use a longer idle time for apps with slow starts so they sleep less often.

</Accordion>
<Accordion title="The app stays asleep after you started it by hand">

**Likely cause:** It should not: starting the app clears the sleeping state on the next check, which runs every minute.

**How to confirm:** Run `levelrail-cli apps sleep status <name>` again after a minute.

**Fix:** If it still reports asleep, run `levelrail-cli apps sleep wake <name>`.

</Accordion>
</AccordionGroup>

### Still stuck

Collect the output of `levelrail-cli apps sleep status <name>`, `levelrail-cli apps logs <name>` and `levelrail-cli doctor`, then see [Troubleshooting](troubleshooting.md).


## Bulk sleep and wake

Sleep or wake several apps and databases at once. Run the plan first. It changes nothing and lists the order, what blocks each item, and which apps use each database.

```bash
levelrail-cli sleep now --apps web,worker --databases main --plan
levelrail-cli sleep now --apps web,worker --databases main
levelrail-cli sleep wake --apps web,worker --databases main
```

- Sleeping handles apps first, then databases.
- Waking handles databases first and waits until they are ready, then apps. Apps that use a database that did not become ready are skipped.
- Each item is checked exactly like the single action. Sleeping a database needs `write:sensitive`, and a database in a protected environment is refused.
- Apps you cannot view are counted as dependents but not named.
- Settings `sleep.bulk.max_targets` and `sleep.bulk.ready_wait_seconds` set the limits.

API: `POST /api/v1/sleep/bulk/plan` and `POST /api/v1/sleep/bulk`. Send the plan's `plan_hash` as `expected_plan_hash` to refuse a plan that changed.

## Sleep schedules

Sleep things at night and over weekends. This schedule sleeps on weekday evenings and wakes on weekday mornings, so weekends stay asleep:

```bash
levelrail-cli sleep schedule create --name nights --timezone Europe/Berlin \
  --sleep-cron "0 20 * * 1-5" --wake-cron "0 7 * * 1-5" --apps web --databases main
levelrail-cli sleep schedule list
levelrail-cli sleep schedule edit SCHEDULE_ID --wake "30 7 * * 1-5" --apps web,worker
levelrail-cli sleep schedule pause SCHEDULE_ID
levelrail-cli sleep schedule resume SCHEDULE_ID
levelrail-cli sleep schedule run SCHEDULE_ID --action sleep
levelrail-cli sleep schedule delete SCHEDULE_ID
```

The dashboard list shows each schedule's last run time and result.

Edit changes only the fields you pass. Pause stops a schedule without deleting it, and resume starts it again without replaying runs missed while it was paused. Run now sleeps or wakes the targets immediately, and either action is allowed, so you can wake early.

An edit makes you the owner of the schedule, because from then on it runs with your permissions, and every target must be one you may sleep and wake. Run now uses your own permissions, not the creator's, and is refused if any target is out of your reach. Agent tokens and session links cannot edit, pause, resume or run schedules.

- A schedule runs with the current permissions of the person or token that created it. If any target is no longer allowed, the whole run is refused and the reason is recorded on the schedule.
- Agent tokens and session links cannot create schedules.
- Wake never starts anything that was stopped by hand.
- After downtime, only a time missed within `sleep.schedules.grace_minutes` still runs. `sleep.schedules.enabled` turns all schedules off.

API: `GET` and `POST /api/v1/sleep/schedules`, `PATCH` and `DELETE /api/v1/sleep/schedules/{id}`, `POST /api/v1/sleep/schedules/{id}/pause`, `/resume` and `/run` (body `{"action":"sleep"}` or `{"action":"wake"}`).
