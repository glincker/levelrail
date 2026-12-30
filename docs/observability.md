---
title: "Observability: metrics, logs, and alerts"
description: Node-local metrics, logs, and alerts with federated queries, no central ingestion.
"og:url": "https://docs.levelrail.com/observability"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grafana/default.svg" alt="Grafana" title="Grafana" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/prometheus/default.svg" alt="Prometheus" title="Prometheus" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/slack/default.svg" alt="Slack" title="Slack" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/discord/default.svg" alt="Discord" title="Discord" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/telegram/default.svg" alt="Telegram" title="Telegram" width="24" height="24" /></span></div>

See what your apps are doing and get told when something breaks. Metrics and logs need no setup:

```bash
levelrail-cli apps metrics my-app --metric cpu_percent --since 1h --step 5m
```

The app series is the average over replicas. For an app with more than one replica, CPU and memory are also stored per replica slot, so one busy replica does not hide in the average. Read them with `--by-replica` (API: `by=replica`, returned in `replicas`), or in the Per replica card on the app's Metrics tab:

```bash
levelrail-cli apps metrics my-app --by-replica --metric memory_usage_bytes
```

The `metrics.max_replica_series` setting (default 10, 0 turns it off) caps the replicas stored per app. Alerts still use the average.

In the dashboard, open an app to see its metrics and logs. Next, add an [alert rule](/alert-rules-and-channels#alert-rules).

Every app gets CPU, memory, network, disk IO and request metrics without any setup. You also get full-text log search with live tail, and alert rules that can notify you by email, Slack, Discord, or a webhook. Metrics and logs stay in each node's local store and the control plane queries them on demand, so there is no separate observability stack to install.

## What this covers

| You want to | Go to |
| --- | --- |
| Query a metric or search logs right now | [Quick start](#quick-start) |
| Find out why an app is slow or down | [Investigating a spike](#investigating-a-spike), [Failure context](#failure-context) |
| Get paged when something breaks | [Alert rules](/alert-rules-and-channels#alert-rules), [Notification channels](/alert-rules-and-channels#notification-channels) |
| Stop alert noise during maintenance | [Silences, maintenance windows, and noise control](/alert-rules-and-channels#silences-maintenance-windows-and-noise-control) |
| Change retention or sampling | [Rollups and retention](/metrics-reference#rollups-and-retention) |
| Script it | [API reference](/observability-api#api-reference), [CLI](/observability-api#cli) |

<Accordion title="For contributors: where this lives in the source">
- `internal/telemetry`: storage and query
- `internal/alerting`: rule evaluation and notification
- `internal/api/metrics.go`, `node_metrics.go`, `database_metrics.go`: metrics handlers
- `logs.go`, `live_logs.go`, `logs_download.go`: log handlers
- `app_resource_usage.go`, `alerts.go`, `notification_channels.go`: supporting handlers
</Accordion>

## Quick start

<Steps>
<Step title="Query one app's CPU over the last hour, in 5-minute buckets">

<CodeGroup>
```bash curl
curl -s -H "Authorization: Bearer $TOKEN" \
  "https://your-control-plane/api/v1/apps/my-app/metrics?metric=cpu_percent&step=5m"
```
```bash CLI
levelrail-cli apps metrics my-app --metric cpu_percent --since 1h --step 5m
```
</CodeGroup>

Response:

```json
{ "metric": "cpu_percent", "points": [
  { "timestamp": "2026-09-12T09:00:00Z", "value": 4.2, "count": 20 },
  { "timestamp": "2026-09-12T09:05:00Z", "value": 5.1, "count": 20 }
] }
```

</Step>
<Step title="Search that app's logs for an error">

<CodeGroup>
```bash curl
curl -s -H "Authorization: Bearer $TOKEN" \
  "https://your-control-plane/api/v1/apps/my-app/logs?from=2026-09-11T00:00:00Z&q=panic"
```
```bash CLI
levelrail-cli apps logs my-app --since 24h --q panic
```
</CodeGroup>

</Step>
<Step title="Connect a Slack channel and test it">

```bash
levelrail-cli channels create --name "on-call" --kind slack --notify-url https://hooks.slack.com/services/...
levelrail-cli channels test <id>
```

</Step>
<Step title="Create a threshold alert that notifies through the channel">

```bash
levelrail-cli apps alerts create my-app --name "high CPU" --kind threshold \
  --metric cpu_percent --comparator ">" --threshold 90 --for-duration 5m \
  --channel-id <channel-id>
```

<Warning>
A rule created without `--channel-id` (and without `--notify-url`) is saved but notifies nobody. The CLI prints a warning, the API returns it in `warnings`, and the dashboard dialog shows a notice.
</Warning>

</Step>
<Step title="Watch it fire">

`levelrail-cli apps alerts list my-app` shows `FIRING=true` once the condition holds for 5 minutes. A delivery row appears under `levelrail-cli channels deliveries <channel-id>`.

</Step>
</Steps>

## Investigating a spike

`GET /api/v1/apps/{name}/investigate?from=&to=` returns everything that explains one time window in a single response. The window can be at most `APP_INVESTIGATE_MAX_SPAN` (default 24h).

- `summary` and `baseline`: request count, rate, 4xx and 5xx share, p50, p95 and p99 for the window and for the equal-length window before it.
- `top_routes` and `status_codes`: the ten busiest route templates with share, 5xx share and mean latency, and the exact status code counts.
- `timeline`: one ascending list of deploys, rollbacks, config, env, secret, domain, scale and [load balancer](/load-balancing) changes (from the same sources as [What changed before an alert](/alert-rules-and-channels#what-changed-before-an-alert), with the most recent effective change flagged `likely_cause`), container restarts (a burst collapses into one entry with a count), and resource saturation (CPU or memory held at or above a threshold for several samples). It looks back `APP_INVESTIGATE_LOOKBACK` before the window, because the cause usually comes before the symptom.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_SATURATION_CPU_PERCENT` | 90 | CPU percent that counts as saturated |
| `APP_SATURATION_MEMORY_PERCENT` | 90 | Memory usage as a percent of its limit that counts as saturated |
| `APP_SATURATION_MIN_SAMPLES` | 2 | Consecutive samples required, so one blip is ignored |
| `APP_INVESTIGATE_LOOKBACK` | 30m | How far before the window changes are collected |
| `APP_INVESTIGATE_MAX_SPAN` | 24h | Widest window accepted |

<Tabs>
<Tab title="Dashboard">
On the app's Metrics tab, click anywhere on a chart to select that moment. The investigation panel opens with the same data. Deploy markers on every chart open the deploy (status, image, commit) on click, and "View logs at this time" opens the Logs tab with the window already set. The **CSV** and **JSON** buttons on the Metrics tab download the CPU, memory and network series for the selected time range.
</Tab>
<Tab title="CLI">
```bash
levelrail-cli metrics investigate <app> [--at T --window 10m | --from T --to T]
```
</Tab>
<Tab title="API">
```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  "https://your-control-plane/api/v1/apps/my-app/investigate?from=2026-09-12T03:00:00Z&to=2026-09-12T03:30:00Z"
```
</Tab>
</Tabs>

## Chart notes

Mark a moment on an app's charts with your own words, such as "sale started". Each note shows on every chart of that app (metrics, requests, traffic and volume size) with its author and time.

- Dashboard: type a note on the app's Metrics tab. It marks now, or the moment you selected on a chart.
- CLI: `levelrail-cli apps chart-notes add <app> "sale started" [--at 2026-01-02T15:04:05Z]`, then `list <app>` and `delete <app> <note-id>`.
- API: `GET` (read), `POST` with `{"text": "...", "at": "..."}` and `DELETE .../{noteId}` (write) on `/api/v1/apps/{name}/chart-notes`. Creating and deleting are audited.

A note is one line, limited by the `resources.description_max_chars` [runtime setting](runtime-settings.md). An app holds at most `charts.notes_max_per_app` notes (500), and a note marks a time within `charts.note_max_offset_days` days (366) of now. Deleting an app deletes its notes.

## Failure context

`GET /api/v1/apps/{name}/failure-context` tells you why an app is down without opening the log viewer.

| State | When |
| --- | --- |
| `crashlooping` | At least `APP_FAILURE_CONTEXT_RESTARTS` (default 3) restarts in the last `APP_FAILURE_CONTEXT_WINDOW` (default 15m) |
| `deploy_failed` | The newest deploy attempt failed |
| `healthy` | Neither of the above |

For a crashloop the response carries the last `APP_FAILURE_CONTEXT_LINES` (default 200) lines of the most recently active container, with the total available. For a failed build it carries the tail of the build output. For any other failed deploy it carries the app's runtime log tail.

The app overview page shows it automatically when the state is not `healthy`, and `levelrail-cli logs failure <app>` prints it.

Notifications carry the same context. A firing crashloop alert attaches the last 200 lines, and so does a failed deploy notification. Chat channels get the last 10 lines (capped at 1200 characters). The generic webhook payload gets `log_lines` with up to 200 and the `attempt_id`.

## Dashboard pages

<AccordionGroup>
<Accordion title="Per-app, database and node metrics" defaultOpen>
- `/apps/$name/metrics` (`MetricsDashboard`): CPU, memory, disk IO, network IO, request rate, error rate, p50/p95/p99 latency and restarts. A range picker (15 minutes to 30 days, or a custom window, kept in the URL so it is a permalink), a "compare to previous period" toggle, and deploy and restart markers on every chart. Series are downsampled server side. Click a deploy marker for its status, image and commit, or click the chart to open the investigation panel for that moment.
- `/databases/$name/metrics` (`DatabaseMetricsDashboard`): the same charts scoped to a [managed database](/managing-databases).
- Node metrics (`NodeMetricsDashboard`): the sum-across-placed-services view plus real disk and patch readings.
</Accordion>
<Accordion title="App health timeline">
`/apps/$name/overview` shows `AppHealthTimeline`, a compact 24h/7d strip answering "what happened to this app, and when". It plots:

- Deploy markers: green succeeded, red failed, blue running.
- Container restarts: amber, bucketed so a burst reads as one marker with a count.
- Shaded error windows: a failed deploy from start to finish, or a crashloop of 3 or more restarts with under 15 minutes between them.

Markers are keyboard focusable with aria labels and show details on hover or focus. Enter or click opens the deploy's logs (deploys) or the app's logs (restarts). It reads only existing data (`GET /api/v1/apps/{name}/deploy-attempts` and the `container_restart_count` metric), so there is no new API or CLI surface: the same data is available from `levelrail-cli apps deploys list` and the metrics API. If telemetry is not configured, only deploys are shown.
</Accordion>
<Accordion title="Logs and slow queries">
- `/apps/$name/logs`: two tabs, `Live` (LiveLogViewer, default) and `Search` (LogSearchPanel). Search filters by text, level, stream, container and structured JSON fields (`key=value`, `key!=value`, `key~text`, `key>n`), takes `from`/`to` from the URL (the investigation panel links here), and "Copy permalink" copies the exact filter and time range. The live tail can be paused without losing lines.
- `/apps/$name/deploys/$deployId/logs` is separate: it tails a specific deploy attempt's output.
- `/databases/$name/logs`: the same live/search pair (LiveDatabaseLogViewer, DatabaseLogSearchPanel) for managed databases.
- `/databases/$name/slow-queries` (`DatabaseSlowQueriesPanel`): the slow query log for Postgres and MySQL, sortable by duration or timestamp with a minimum-duration filter.
</Accordion>
<Accordion title="Fleet overview and alerts">
- **Dashboard home**: `FleetUtilizationSummary` shows a compact fleet-wide CPU/memory/disk card (backed by `GET /api/v1/nodes/resource-usage`, polled every 30 seconds), above `TopResourceConsumers` (ranks every app by latest CPU, memory and network reading, backed by `GET /api/v1/apps/resource-usage`) and `FleetResourceChart` (a 30-minute rolling history of total CPU and memory across all apps, polled every 30 seconds from the same endpoint). All three render nothing when telemetry is unconfigured or no samples exist.
- **Nodes list** (`/nodes`): the CPU, Memory and Disk columns read the same `GET /api/v1/nodes/resource-usage` snapshot, keyed by node ID.
- `/apps/$name/alerts` (`AlertRulesPanel`): lists, creates, edits and deletes alert rules, and shows each rule's current firing state.
- **Settings -> Notification channels** (`NotificationChannelTable`): connect, edit, delete, test, and view delivery history for channels.
</Accordion>
</AccordionGroup>

## Live tailing vs stored search vs download

<img src="/assets/screenshots/logs-light.png" alt="Levelrail live log viewer with full-text search" className="block dark:hidden" />
<img src="/assets/screenshots/logs.png" alt="Levelrail live log viewer with full-text search" className="hidden dark:block" />

Live tail, stored search and download are three ways to read the same log store.

Log collection resumes where it stopped. After a control plane restart, or when a container exits and its log stream reconnects, collection continues from the newest stored line for that container. It does not re-read Docker's whole buffer, so lines are not duplicated.

| Read | Endpoint | Use it for |
| --- | --- | --- |
| Live tail (SSE) | `GET /api/v1/apps/{name}/logs/stream` | Watching an app right now |
| Stored search | `GET /api/v1/apps/{name}/logs` | "Why was this app slow at 3am last Tuesday" |
| Download | `GET /api/v1/apps/{name}/logs/download` | Support tickets and archives |
| Compact query | `levelrail-cli logs query <app>`, MCP `query_logs` | Agents and quick triage |
| Database logs | `/api/v1/databases/{name}/logs`, `/logs/stream` | Same as apps, for managed databases |

<AccordionGroup>
<Accordion title="Live tail details" defaultOpen>
- Opens with a short backfill: the last 5 minutes, capped at 200 lines, oldest first. If that window is empty, it widens to 1 hour, then 24 hours, then 7 days, so a quiet container still shows its last output.
- Streams every new line as `LogCollector` receives it from Docker.
- The handler subscribes to the live broadcaster before running the backfill query, so there are no gaps.
</Accordion>
<Accordion title="Stored search parameters">
| Parameter | Meaning |
| --- | --- |
| `from`, `to` | RFC3339 window, default last hour |
| `q` | Full-text phrase |
| `stream` | `stdout` or `stderr` |
| `container` | Container id prefix |
| `field` | Repeatable structured JSON filter, at most 8 |
| `level` | Minimum level: trace, debug, info, warn, error, fatal |
| `limit` | Keep only the newest N matches |

- Field filters look like `field=status=500`, `field=route~/pay`, `field=latency>=250`. Dotted keys such as `req.user.id` reach nested objects. A line that is not JSON, or lacks the key, matches only `!=`.
- `level` keeps lines at or above it, using the JSON `level` or `severity` field or a level token near the start of a plain line. Lines with no detectable level are dropped when it is set.
- Each entry carries its `container` id and, when detected, a `level`. The response lists the `containers` that matched (before the container filter) with line counts, and `total` (matches before `limit`).
</Accordion>
<Accordion title="Compact query for agents">
`levelrail-cli logs query <app>` and the MCP `query_logs` tool filter by level, time window (`--since` and `--until`, a duration or RFC3339), deploy attempt (`--deploy`, the window from that attempt's start to the next attempt's start) and text (`--text`).

It returns an excerpt of the newest matching lines, never a full dump: at most `--max-lines` lines (default 100) and a byte cap (default 8 KB, set with `--max-bytes` or `APP_MCP_LOG_MAX_BYTES`), plus counts and a notice such as `showing 40 of 1,812 matching lines (newest), use since/until or level to narrow`. It uses stored search with `level` and `limit`. `--json` prints the excerpt as one object.
</Accordion>
<Accordion title="Download and database logs">
**Download** takes the same `from`, `to` and `q` filters as stored search and returns a plain-text attachment (not JSON), capped at 5,000 lines. From the CLI, `levelrail-cli apps logs --file <path>` writes the entries to a new file (mode 0600, never overwrites). The browser download and `curl` with query params and a bearer token also work.

**Database logs** mirror the app endpoints exactly (same query params, same SSE shape) and use the resource ID prefix `database:` instead of `service:`. Databases also have a download endpoint, `GET /api/v1/databases/{name}/logs/download`, and `levelrail-cli databases logs <name> --file <path>` writes it to a new file.
</Accordion>
<Accordion title="Reading lines in the log viewer (client side)">
- Each row gets a subtle level tag (ERR, WRN, INF, DBG) detected from JSON `level` or `severity` keys, `level=WARN` style key/value pairs, or a leading `ERROR`, `WARN`, `INFO` or `DEBUG` prefix.
- The level chips (All, Errors, Warnings, Info, Debug) filter by detected level. Errors also includes every stderr line.
- Click a row to expand it: JSON lines are pretty printed, other lines wrap in full, and Copy line copies the raw text.
- "Jump to first error" scrolls to the first error or stderr line in the current view.
</Accordion>
</AccordionGroup>

## One log drain for many apps

In the dashboard, an app's log drain card can send the app to a destination you already use, and **Use it on other apps** applies the same drain to the apps you select. It replaces any drain those apps already have.

`levelrail-cli apps log-drain set` also takes `--all`, `--project ID` or repeated `--app NAME` in place of one app name. Logs leave the server and can hold personal data. The plan names the destination host only, never the full address, token or header value.

```bash
levelrail-cli apps log-drain set --all --type splunk --target "$SPLUNK_URL" --token-file ./hec-token --dry-run
levelrail-cli apps log-drain set --all --type splunk --target "$SPLUNK_URL" --token-file ./hec-token
```

- The credential comes from `--token-file` or `--header-value-file` (`-` reads stdin, which then needs `--yes`), from `--token-env` or `--header-value-env`, or from a hidden prompt. It cannot be copied from an existing drain, because the server never returns it.
- An app with a different drain is left as it is unless you pass `--replace`. A switched off drain stays off.
- An app that already has this drain is left alone. To send a new token or header value to those too, add `--replace-credential`.
- Apps are written one at a time. If the first one reports a failing delivery, the rest are not changed. "No data yet" is not a failure, and it is not proof of delivery either. The server picks up a changed drain within 30 seconds, so earlier news is ignored and `--wait` defaults to 45 seconds. A failing app keeps the new drain: the output says how to go back.
- A target with a credential in its query (such as `token=` or `key=`) is refused.
- Preview apps are left out of `--all` and `--project`. Apps created later are not covered, so run the command again.
- Comparing an existing address needs a token with `read:sensitive`; without it such apps may show as not checked.

## Troubleshooting

<AccordionGroup>
<Accordion title="Metrics missing or incomplete for an app">

Likely cause: The app was just created and metrics have not been collected yet (first sample takes up to 15 seconds), or the app has no traffic.

How to confirm: Check the app status: `levelrail-cli apps status <app>` should show it is running. Try generating some traffic: `curl https://<app-domain>` or run a load test. Wait 30 seconds and query metrics again: `levelrail-cli apps metrics <app> --metric cpu_percent`.

Fix: Wait for the first sample on a new app, and generate traffic for an idle one. If metrics are still missing after 2 minutes on a running app, check that it receives traffic.

Still stuck: check the control plane logs: `lrail logs --since 5m | grep telemetry`.

</Accordion>
<Accordion title="Alert not firing even though threshold is exceeded">

Likely cause: The rule is disabled, silenced, in a flapping state, or the metric is not being collected.

How to confirm: Check the rule: `levelrail-cli apps alerts list <app>` shows enabled/disabled status. Check if it is silenced: `levelrail-cli alerts silences list` shows active silences. Run the metric query manually: `levelrail-cli apps metrics <app> --metric <metric-name>` to confirm the metric is above the threshold.

Fix: Enable the rule if it is disabled: `levelrail-cli apps alerts update <app> <rule-id>`. Remove any silence: `levelrail-cli alerts silences delete <silence-id>`. If the metric is not being collected, ensure the app is running and has traffic.

Still stuck: Check rule details with `levelrail-cli apps alerts list <app> --json | jq`.

</Accordion>
<Accordion title="Notification channel test fails">

Likely cause: The URL is invalid, the service is unreachable, or the credentials are wrong.

How to confirm: Test the channel: `levelrail-cli channels test <channel-id>`. Check the delivery history: `levelrail-cli channels deliveries <channel-id>` shows recent send attempts and any errors.

Fix: Verify the webhook URL is correct and the service is reachable. For Slack, regenerate the webhook URL if it has expired. For email, ensure the email address is correct. Update the channel: `levelrail-cli channels update <channel-id> --notify-url <new-url>`, then test again.

</Accordion>
<Accordion title="Logs not showing up in the explorer">

Likely cause: The app was just created (first logs take a moment), or the app is not generating any logs.

How to confirm: `levelrail-cli apps status <app>` shows it running, and `levelrail-cli apps logs <app> --since 5m` returns lines.

Fix: Wait a moment for logs to be collected and indexed. A healthy app that writes nothing to stdout or stderr has no logs to show, so make a request to it to generate some.

Still stuck: Check if logs exist at all: `levelrail-cli apps logs <app> --since 24h | head -20`.

</Accordion>
<Accordion title="Slow query analysis not showing top queries">

Likely cause: The database is new and has not had slow queries yet, or the slow query threshold is too high.

How to confirm: Check if slow queries are being logged: `levelrail-cli databases slow-queries <name> --limit 5` returns nothing or a short list. For Postgres, check the `log_min_duration_statement` setting on the database.

Fix: Lower the slow query threshold if it is too high: on the control plane, set `APP_DATABASE_SLOW_QUERY_THRESHOLD_MS` to a lower value (default is 1000 ms). Run a slow query intentionally to test: `psql ... -c "SELECT COUNT(*) FROM <large-table>"`. Wait for the next sample interval (15 seconds) and check again.

</Accordion>
<Accordion title="Alert history shows many flapping alerts">

Likely cause: The metric is oscillating around the threshold, causing the alert to fire and resolve repeatedly.

How to confirm: Check the alert history: `levelrail-cli alerts history --app <app> --rule <rule-id>` shows fire and resolve events. Look for rapid alternation. Check the metric graph: `levelrail-cli apps metrics <app> --metric <metric-name>` shows the value oscillating.

Fix: Adjust the rule's flap threshold or flap window to require more consecutive violations before firing: `levelrail-cli apps alerts update <app> <rule-id> --flap-threshold 3 --flap-window 5m`. This prevents noise while keeping the alert useful.

</Accordion>
</AccordionGroup>

## More in this guide

<CardGroup cols={2}>
  <Card title="Alert rules and channels" href="/alert-rules-and-channels">
    Get notified, silence noise and review history.
  </Card>
  <Card title="Metrics, capacity and retention" href="/metrics-reference">
    What is collected, how long it is kept, and capacity.
  </Card>
  <Card title="Export and traces" href="/telemetry-export">
    OpenTelemetry presets, log drains, traces and slow queries.
  </Card>
  <Card title="API and CLI" href="/observability-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>

## See also

To transform logs before storage or export, see [Log pipelines](/log-pipelines) for rules that redact secrets, drop noise, parse JSON fields and handle multiline records. To cap how much one app can store and find the noisiest apps, see [Log volume budgets](/log-budgets).

<CardGroup cols={2}>
  <Card title="Public status page" href="/status-page">
    Opt-in read-only page with component status, uptime bars and incidents.
  </Card>
  <Card title="API Reference" href="/api-reference#telemetry">
    Full telemetry endpoint documentation.
  </Card>
  <Card title="Feature Catalog" href="/feature-catalog">
    Metrics and logs in the platform overview.
  </Card>
  <Card title="Architecture" href="/architecture">
    Telemetry design decisions and phase 2 rationale.
  </Card>
</CardGroup>

## Sections that moved {#sections-that-moved}

Older links to this page still work. Details now live here:

- <span id="alert-history" /><span id="alert-rules" /><span id="alert-templates" /><span id="auto-rollback" /><span id="backup-missing-rule-logic" /><span id="browser-push-webpush" /><span id="cli-and-mcp" /><span id="crashloop-handling" /><span id="default-certificate-expiry-alerts" /><span id="destination-checks-and-visibility" /><span id="flapping-grouping-and-rate-limits" /><span id="maintenance-windows-and-node-down-inhibition" /><span id="node-pressure-thresholds-live-and-per-node" /><span id="notification-channels" /><span id="notifications" /><span id="on-crashloop" /><span id="on-slo-burn" /><span id="platform-wide-rules-and-thresholds" /><span id="quiet-hours" /><span id="retries-test-send-and-delivery-history" /><span id="rule-kinds-and-their-configuration" /><span id="secrets-in-alert-output" /><span id="silences" /><span id="silences-maintenance-windows-and-noise-control" /><span id="slo-burn-rate-alerts" /><span id="what-changed-before-an-alert" />[Alert rules and channels](/alert-rules-and-channels)
- <span id="api-reference" /><span id="channels-and-browser-push" /><span id="cli-and-api" /><span id="fixed-configuration-and-scope" /><span id="metrics-and-resource-usage" /><span id="metrics-collectors" /><span id="node-metrics" /><span id="not-built-yet-deliberate-gaps" /><span id="silences-maintenance-windows-and-history" />[API and CLI](/observability-api)
- <span id="app-metrics-endpoint" /><span id="batched-apps-overview" /><span id="capacity-forecast" /><span id="delivery-metrics" /><span id="downsampling-and-period-comparison" /><span id="fleet-utilization" /><span id="health-readiness-score" /><span id="how-it-actually-works" /><span id="how-remote-nodes-report-memory" /><span id="mcp-and-go" /><span id="referrers-and-countries" /><span id="request-metrics-red" /><span id="resource-usage-ranking" /><span id="rollups-and-retention" /><span id="route-and-status-breakdown" /><span id="what-gets-collected" /><span id="why-node-local-not-a-central-store" />[Metrics, capacity and retention](/metrics-reference)
- <span id="axiom" /><span id="better-stack" /><span id="database-slow-query-log" /><span id="datadog" /><span id="export-presets" /><span id="exporting-to-opentelemetry" /><span id="external-log-drains" /><span id="generic-otlphttp" /><span id="grafana-cloud" /><span id="grafana-loki" /><span id="honeycomb" /><span id="traces" /><span id="why-mysql-reads-a-file-instead-of-the-log-stream" />[Export and traces](/telemetry-export)
