---
title: "Metrics, capacity forecast and retention"
sidebarTitle: "Metrics, capacity and retention"
description: "Which metrics are collected, request metrics, route and referrer breakdowns, fleet capacity forecast, health score, rollups, retention and delivery metrics."
"og:url": "https://docs.levelrail.com/metrics-reference"
---

Find out what is measured, what each view shows and how long data is kept.

## What gets collected

**Per app or database** (`service:<name>` and `database:<name>`): the collector writes 7 metrics, matching `web/src/types/metrics.ts`'s `MetricName`.

| Metric | Meaning |
| --- | --- |
| `cpu_percent` | CPU use |
| `memory_usage_bytes`, `memory_limit_bytes` | Memory use and limit |
| `network_rx_bytes`, `network_tx_bytes` | Network IO |
| `disk_read_bytes`, `disk_write_bytes` | Disk IO |

**Per node** (`node:<id>`): `GET /api/v1/nodes/{id}/metrics` returns two kinds of reading.

1. **Sum across placed services** for `cpu_percent`, `memory_usage_bytes`, `network_rx_bytes`, `network_tx_bytes`, `disk_read_bytes`, `disk_write_bytes`. This is a sum of already-collected per-container samples, not true host utilization (`internal/agent` has no host-level stats collection). `memory_limit_bytes` is excluded to avoid multiplying the host's approximate total memory by N containers.
2. **Real per-node readings** for disk usage and OS patch counts (`disk_used_bytes`, `disk_total_bytes`, `os_patches_available`, `os_security_patches_available`), collected directly by `HostDiskCollector` and `HostPatchCollector`.

The response includes `resource_count`: how many placed services contributed a sample (for summed metrics), or `1` or `0` for whether host data exists (for real per-node metrics).

**Request metrics (RED)**, measured at the ingress with no app changes: see [Request metrics](#request-metrics-red).

<Note>
Container restart count, build duration and deploy frequency are recorded as discrete events or computed client-side from deploy-attempt history, not as continuous collectors.
</Note>

## Reconciler series on the scrape

`GET /metrics` also carries the reconcile engine for callers with platform scope. Names carry the instance prefix.

| Series | Meaning |
| --- | --- |
| `reconcile_controller_lag_seconds{reconciler}` | Age of the oldest desired change a reconciler has not yet observed |
| `reconcile_queue_workers`, `reconcile_queue_depth`, `reconcile_queue_in_flight` | Queue workers, waiting keys and running keys |
| `reconcile_queue_oldest_wait_seconds`, `reconcile_queue_slow_path` | Oldest wait and keys parked on the slow path |
| `reconcile_queue_kind_depth{kind}`, `_kind_in_flight{kind}`, `_kind_oldest_wait_seconds{kind}` | The same view per resource kind |
| `reconcile_queue_shed_total` | Counter of keys shed under backpressure |
| `reconcile_queue_kind_retries_total{kind}`, `_kind_dropped_total{kind}` | Retries spent and failed keys parked after the retry budget ran out, per kind |
| `reconcile_queue_kind_parked{kind}` | Keys parked until the next full resync, per kind |
| `reconcile_duration_seconds{kind}` | Histogram of reconcile run time per kind. The only label is the kind, never an app id |

A failing controller retries with exponential backoff and jitter, set by `reconcile.retry_base_ms` and `reconcile.retry_cap_ms`. After `reconcile.retry_max` retries, or when its kind spends more than `reconcile.retry_budget_per_minute`, it parks and runs again at the next full resync.

## App metrics endpoint

An app that serves metrics in the text exposition format can have them stored next to platform metrics. Set the container port and path once:

```
levelrail-cli apps metrics web --scraped --scrape-port 9100 --scrape-path /metrics
levelrail-cli apps metrics web --scraped                       # list stored names
levelrail-cli apps metrics web --scraped --metric http_requests_total --since 6h
levelrail-cli apps metrics web --scraped --scrape-off
levelrail-cli apps metrics web --scraped --scrape-detect      # find the /metrics port
```

The same target and a metric picker sit at the bottom of the app's Metrics page. **Find metrics** there tries the app's declared port and, when exec is enabled for the app, its listening ports, and saves the first `/metrics` endpoint that answers. It asks before replacing a target you already set. The API for it is `POST /api/v1/apps/{name}/scrape-target/detect` (needs `write`, add `?replace=true` to overwrite a target).

API: `GET|PUT|DELETE /api/v1/apps/{name}/scrape-target` and `GET /api/v1/apps/{name}/scraped-metrics[?metric=&from=&to=]`.

The control plane only ever connects to the app container's own address on its own app network; the port and path are the only inputs, a path with a host, query or `..` is refused, and redirects are never followed. Invalid metric or label names, label names over 64 bytes, label values that are not UTF-8, non-finite values and series with too many labels are dropped. Each label set is stored once and samples point to it. A failed scrape records a short fixed reason (refused, timed out, status, too large, redirect) on the target, never the raw error. Limits are runtime settings that apply live (each seeded by its env var):

| Setting | Default | What it bounds |
| --- | --- | --- |
| `app_metrics.scrape_interval` | 60s | time between scrapes |
| `app_metrics.scrape_timeout` | 5s | one scrape, connect plus body |
| `app_metrics.max_body_bytes` | 1048576 | response size; larger fails the scrape |
| `app_metrics.max_series` | 500 | distinct series stored per scrape |
| `app_metrics.max_labels` | 10 | labels per series |
| `app_metrics.retention_hours` | 72 | how long samples are kept |
| `app_metrics.query_max_points` | 10000 | samples one query returns |
| `app_metrics.max_label_bytes` | 65536 | label text kept per scrape |
| `app_metrics.max_stored_rows` | 500000 | samples stored per app; at the limit new scrapes are dropped |
| `app_metrics.scrape_workers` | 4 | apps scraped at once (1 to 16) |

Reads need read access to the app, so a team member only sees apps of their own teams.

## Request metrics (RED)

Every proxy and static route in the embedded Caddy goes through a small `request_stats` handler (`internal/ingress/request_stats.go`). It times the request and counts it into fixed in-memory counters per route host. Idle cost is near zero and nothing is written to log files.

- Query strings and client addresses are never read.
- Request paths are reduced to a bounded route template (see [Route and status breakdown](#route-and-status-breakdown)), so cardinality stays bounded.
- The sampler drains the counters every 15 seconds, maps hosts to apps through the ingress route table, and writes only non-zero values under the app's `service:<name>` resource id. Platform routes (dashboard, registry, models) are not attributed to an app.
- Requests rejected by the WAF or rate limiter count as 4xx. Load balancer and proxy failures (502, 503, 504 raised by the reverse proxy) also count under `http_upstream_errors`.

Metrics are per-tick counter deltas, and a tick with no traffic writes nothing.

| Metric | Meaning |
| --- | --- |
| `http_requests` | Requests finished |
| `http_responses_2xx`, `_3xx`, `_4xx`, `_5xx` | Requests by status class |
| `http_upstream_errors` | Proxy failures (502, 503, 504) returned by the reverse proxy |
| `http_waking` | Responses given while the app was waking. They are not counted in the status class counters. Request summaries report it as `waking`. |
| `http_bytes_in`, `http_bytes_out` | Request content length and response body bytes |
| `http_latency_bucket_<le>` | Latency histogram, upper bounds 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000 ms plus `inf` |

Percentiles are estimated from the summed histogram buckets (linear interpolation inside a bucket), so they merge correctly across time buckets, rollup tiers and nodes.

<Tabs>
<Tab title="Dashboard">
The Metrics tab of an app.
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps requests <name>
```
</Tab>
<Tab title="API">
`GET /api/v1/apps/{name}/requests?from=&to=&step=` returns rate, 4xx and 5xx error rate, p50, p95, p99, bytes, upstream errors and a summary. `GET /api/v1/apps/{name}` also carries a `requests` summary (rate, error rates, p95 over `APP_REQUESTS_SUMMARY_WINDOW`, default 5m) that later features such as auto-rollback and SLO alerts can consume.
</Tab>
<Tab title="MCP and Go">
The `get_app_requests` MCP tool. In Go, `telemetry.SummarizeRequests(ctx, querier, app, window, now)`.
</Tab>
</Tabs>

## Alert from a chart

The CPU and memory charts on an app's Metrics page have an **Alert me** button. It opens a short form with a limit taken from the readings in the shown time: the highest one plus 20 percent, for at least 5 minutes. A memory limit is held at 95 percent of the app's memory limit, so the alert can still fire. CPU is entered as percent of one core and memory in MiB.

No limit is suggested when the shown time is under one hour, has fewer than 30 readings, has none, or is all zero. The form also shows how often the readings went above the limit, lists an existing rule for the same metric in place of creating a second one, and says when no notification channel would be told. Nothing is saved until you press **Create rule**.

The defaults are build settings of the dashboard: `VITE_ALERT_SUGGEST_HEADROOM_PERCENT`, `VITE_ALERT_SUGGEST_MIN_POINTS`, `VITE_ALERT_SUGGEST_MIN_RANGE_MS`, `VITE_ALERT_SUGGEST_MEMORY_CAP_PERCENT` and `VITE_ALERT_SUGGEST_FOR_DURATION`.

## Route and status breakdown

To tell you which route made the 3am spike slow, the request handler also counts, per app and minute, requests, 4xx, 5xx and total latency per **route template**, and requests per **exact status code**.

Only the URL path is read. A path is cut to its first segments, and any segment that looks like an identifier (digits, hex, UUID, long tokens) becomes `:id`, so `/api/users/42/orders/9f86d081...` is stored as `/api/users/:id/*`. Distinct routes per tick are capped, with the rest folded into `other`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_REQUEST_ROUTES` | on | Set to `off` to stop recording routes. Exact status codes are still counted |
| `APP_REQUEST_ROUTE_MAX` | 50 | Distinct routes kept per tick before `other` |
| `APP_REQUEST_ROUTE_DEPTH` | 3 | Path segments kept in a template |

The breakdown is stored in `telemetry.db` at one minute resolution and pruned with `APP_METRICS_RETENTION_1M`. It is node-local like the rest of the telemetry and merges across nodes through the same query layer.

## Referrers and countries

The app Traffic tab, `levelrail-cli traffic <app> --window 7d` and the `get_app_traffic` MCP tool also show the top referrer hosts and top countries, next to per replica percentiles. The Traffic tab charts draw a line at every deploy, so a latency step at 3am can be matched to the release that caused it.

Only the host of the `Referer` header is kept (never the path or query), and requests with no referrer count as `direct`. Requests whose referrer is the app's own host are skipped as `direct`. Countries appear only when a geo source is active (`APP_GEOIP_DB` or a trusted country header such as `CF-IPCountry`); with none, the countries list is empty and nothing is looked up. No client address is stored, and no script runs in the visitor's browser.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_REQUEST_AUDIENCE_MAX` | 32 | Distinct referrer hosts and countries kept per tick before `other` |

The counts live in `telemetry.db` at one minute resolution, pruned with `APP_METRICS_RETENTION_1M`, and merge across nodes through the same query layer. Windows are `5m`, `1h`, `24h` and `7d`.

## Downsampling and period comparison

Every series query bounds its size instead of returning raw 15 second samples for a long range.

- `GET /api/v1/apps/{name}/metrics` also returns `markers` (`at`, `kind` deploy, rollback or config, `deploy_id`, `commit`, `actor`) for changes inside the window. `levelrail-cli apps metrics` prints them as a short list. The runtime setting `metrics.max_markers` (default 50) caps them, newest kept.
- `max_points=N` on `GET /api/v1/apps/{name}/metrics` and `/requests` widens the bucket to the smallest round step (15s up to 24h) that keeps the series within N points. The dashboard and CLI send 600. `APP_METRICS_MAX_POINTS` (default 600, at most 5000) is the largest value the server honours. A 7 day range at 15 second resolution is 40,320 raw samples and comes back as 336 points.
- Each metric point carries `max`, the largest raw sample in its bucket, so a one minute spike survives averaging into a 30 minute bucket.
- `compare=previous` adds `previous_points`, the equal-length window before `from`, with timestamps shifted forward so it overlays the current series. `/requests` also returns `previous_summary`.
- Queries pick raw, 1 minute or 1 hour rollup tiers (see [Rollups and retention](#rollups-and-retention)), so a long range never scans raw rows.

## Resource-usage ranking

`GET /api/v1/apps/resource-usage` tells you what every app is doing right now in one call, so a page load does not fire one query per app.

- Every app that exists is included, including ones with no samples yet (a freshly deployed app appears as a zero-usage row, not missing).
- Each field (`cpu_percent`, `memory_usage_bytes`, `memory_limit_bytes`, `network_rx_bytes`, `network_tx_bytes`) is present only when a sample has been recorded.
- One `LatestByMetric` call per metric, not one query per app.
- A stopped app or silent node has no current reading: samples older than 5 minutes (longer when the collection intervals are longer) are left out here, in the apps overview and in fleet utilization.

## Batched apps overview

`GET /api/v1/apps-metrics` returns, in one response, every app the caller can read with its latest CPU and memory, a one hour request rate, 5xx error rate, p95 latency, a 12 point request-rate sparkline (5 minute buckets) and the last deploy time.

- Pass `?names=a,b` to limit it.
- The dashboard apps list and home tiles read only this endpoint, so a page of apps costs one request instead of two per row.
- The number of apps included is capped by `APP_APPS_METRICS_MAX` (default 200).
- CLI: `levelrail-cli apps overview [name ...]`.

## Fleet utilization

`GET /api/v1/nodes/resource-usage` tells you how full your servers are in one call. It is the node-scoped counterpart to `apps/resource-usage`, read by the node list's CPU, memory and disk columns and the dashboard's fleet summary card. The response is `{ "nodes": [...], "fleet": {...} }`.

**Each node row**

- `cpu_percent` and `memory_usage_bytes` are the sum of every placed service's latest sample (sum of containers, not a true host read).
- `memory_total_bytes`, `disk_used_bytes` and `disk_total_bytes` are real host reads, but today only the node running the control plane populates the disk fields (see [Not built yet](/observability-api#not-built-yet-deliberate-gaps)). A field is absent, not zero, when nothing has reported it.
- Memory attribution: `levelrail_memory_bytes`, `other_containers_memory_bytes` (with the largest few in `other_containers`) and `system_memory_bytes` split a node's used memory, and always sum with the placed-services figure to the used total (`memory_total_bytes` minus `memory_available_bytes`).

<Accordion title="How remote nodes report memory">
The local node reads its own figures. A remote node's agent sends a periodic host report (memory total and available, its own process RSS, and its running containers that carry no Levelrail instance label, top 5 by memory), and the control plane merges it into the same row, so `memory_total_bytes` and `memory_available_bytes` are populated for remote nodes too. Reports are held in memory and expire after 3 minutes. An agent that predates host reports sends none, and its row keeps the placed-services-only shape.
</Accordion>

**The `fleet` rollup** sums every node's numbers.

- `total_cpu_percent` is a raw sum, not a percentage of fleet capacity (the node resource usage endpoint does not use the core count agents report).
- `memory_used_percent` and `disk_used_percent` are only computed from nodes that reported a capacity figure. `nodes_with_memory_capacity` and `nodes_with_disk_capacity` say how many of `node_count` that covers, so a 3-node fleet where only 1 node has host metrics reads as "1/3 nodes reporting", never as if the percentage covered the whole fleet.

## Capacity forecast

`GET /api/v1/nodes/{id}/capacity-forecast` estimates how long until disk or memory runs out at the current rate. It is a rough heads-up built from the same `disk_used_bytes`, `disk_total_bytes`, `memory_total_bytes` and `memory_available_bytes` host samples the fleet views already read, not a second collector.

The method (`kit/forecast`) is an ordinary-least-squares line fit over the lookback window's samples, projected forward to the resource's total capacity. It assumes the recent rate of change continues in a straight line, which real usage rarely does (a cleanup, a larger image, a burst of logs all bend the line). Every response carries a plain-English disclaimer in `note`.

```json
{
  "node_id": "node_a",
  "lookback_window": "336h0m0s",
  "disk": {
    "current_used_bytes": 42000000000,
    "total_bytes": 50000000000,
    "slope_bytes_per_day": 400000000,
    "days_until_full": 20,
    "projected_full_at": "2026-10-22T00:00:00Z",
    "sample_count": 120,
    "coverage_window": "240h0m0s"
  },
  "memory": null,
  "note": "Rough projection from the recent usage trend, assuming it continues in a straight line. This is a heads-up, not a guarantee: real usage rarely grows this predictably."
}
```

<Warning>
`disk` and `memory` are `null`, not a zero-value object, when there is not enough history (fewer than 6 samples, or samples spanning less than 6 hours) or when the fitted trend is flat or improving (slope `<= 0`). Read absence as "nothing to warn about", never as "0 days left". The node detail page's forecast card follows the same rule and renders nothing when both are absent.
</Warning>

- The lookback window defaults to 14 days and is overridable with `APP_CAPACITY_FORECAST_LOOKBACK` (a Go duration string, e.g. `720h`).
- It is a deterministic, read-and-suggest layer: never an external model, never applied automatically.
- CLI: `levelrail-cli nodes capacity-forecast <id>`.

## Disk history forecast

`GET /api/v1/system/disk/history` carries a `forecast` for the data disk with a range around the estimate:

```json
{
  "days_until_full": 30,
  "days_until_full_min": 20,
  "days_until_full_max": 45,
  "basis_days": 14
}
```

`days_until_full_min` is the soonest date and `days_until_full_max` the latest. A `null` maximum means the disk may never fill at the low end of the growth rate. All three estimates are `null` when there is no forecast.

## Health & readiness score

`GET /api/v1/apps/{name}/health-score` combines signals this page otherwise shows one at a time into a pass, warn or fail verdict per category. It is computed live on every call (no new reconciler loop, no cache) and is read only: every category reads data an existing endpoint already exposes.

| Category | Pass | Warn | Fail |
| --- | --- | --- | --- |
| Deploy health | Last 5 finished deploy attempts all succeeded | Some recent attempts failed, or no finished attempts yet | Most recent attempt failed, or a `crashloop` alert rule is currently firing |
| Security | TLS healthy for every domain and every `{ secret: true, required: true }` env var has a stored value | Certificate expiring soon, or no certificate issued yet for a domain | Certificate expired, or a required secret is missing |
| Resilience | Readiness/liveness probe configured and every named volume's most recent backup succeeded | No health check configured, a volume has no backup schedule, or a scheduled backup has never run | Most recent backup attempt failed for a volume |
| Observability | At least one enabled alert rule with a notification channel or `notify_url` attached | Alert rules exist but are disabled or have nowhere to notify | No alert rules configured for this app |

The TLS check reuses `alerting.ListCertificates`, the same computation behind `GET /api/v1/certificates` and a `cert_expiry` rule, scoped to the app's own domains. The crashloop check reads a `crashloop` rule's persisted `firing` state, not the live in-memory restart tracker.

Dashboard: the **Health & readiness** panel on an app's Overview tab (`AppHealthScorePanel`), polling every 30 seconds while open. CLI: `levelrail-cli apps health-score <name>`.

## Delivery metrics

Four numbers computed from deploy history, on the Deployments page, from `GET /api/v1/delivery-metrics` (every app you can read, narrowed by `project` and `environment`), from `GET /api/v1/apps/{name}/delivery-metrics`, and from `levelrail-cli delivery-metrics [--app NAME | --project ID] [--window 30d]`.

A change is a finished deploy of new work. Restarts, starts, stops, and deploys that are queued, held, canceled, superseded or refused are not counted. A rollback (manual or automatic) is a recovery, not a change.

| Metric | Definition |
| --- | --- |
| Deploy frequency | Successful changes per day over the window. |
| Lead time | Median time from commit to successful deploy, first deploy of each commit only. |
| Change failure rate | Changes that finished failed, or that a rollback replaced, divided by all changes. |
| Time to restore | Median time from a failed change to the next successful deploy of the same app. |

A metric reads **unknown**, with a reason, when there is not enough data. It is never shown as zero instead. The failure rate and both medians need a minimum number of samples.

Limits to keep in mind:

- Lead time is only counted where the commit time is stored: deploys that waited in the queue or behind a freeze after a push, and the latest push applied to each app. Other deploys do not contribute, so it often reads unknown.
- A failed change counts even if the previous release kept serving. Time to restore measures the gap until a deploy succeeded, not measured downtime.
- A failure that started before the window is not seen. Deleted apps and pruned history are not included.

The window is `30d` by default and takes whole days or a duration of at least 24 hours. These runtime settings bound the read and apply to the next request: `delivery_metrics.max_window` (default `8760h`), `delivery_metrics.scan_limit` (default `20000` deploys) and `delivery_metrics.min_samples` (default `3`). `APP_DELIVERY_MAX_WINDOW`, `APP_DELIVERY_SCAN_LIMIT` and `APP_DELIVERY_MIN_SAMPLES` only set the starting values. When the scan limit is reached the response sets `truncated` and `covered_since`, and the numbers cover only that span.

## Why node-local, not a central store

Most platforms in this category, and hosted observability vendors, centralize: they ship every metric and log line to one place, index it there, and query it there. Every container on every node then writes to that store, and the central index keeps growing whether or not anyone queries it.

Levelrail keeps metrics and logs where they are collected, in each node's own SQLite-backed store (the same `modernc.org/sqlite` used elsewhere in the control plane). The control plane queries agents on demand instead of ingesting continuously.

<Tip>
Today there is exactly one node (control plane and agent share a process, see `internal/agent`'s in-memory transport), so a "federated query" fans out to a single source. When a second node appears, nothing changes for you. The same queries and dashboards work against more sources.
</Tip>

## How it actually works

```mermaid
graph LR
    A["Container<br/>Docker Stats"] -->|15s samples| B["Agent<br/>Collector"]
    B -->|compress| C["Node-Local<br/>SQLite Store"]
    C -->|federated query| D["Control Plane<br/>Query Engine"]
    D -->|merge results| E["Dashboard<br/>& API"]
    F["Container<br/>Logs"] -->|stream| B
    F -->|full-text<br/>index| C
    G["SSE Subscribers"] -.->|live tail| B
    style A fill:#f9f
    style C fill:#bbf
    style E fill:#9f9
```

**Metrics collection.** `internal/telemetry.Collector` samples every running container's Docker stats every 15 seconds by default (the `metrics.sample_interval` runtime setting, 5 seconds to 5 minutes, applies live). Samples are stored under resource IDs:

| Resource ID | Used for |
| --- | --- |
| `service:<name>` | An app |
| `database:<name>` | A managed database |
| `node:<id>` | Per-node readings such as disk usage |

The same scheme is used across `internal/alerting`, the log store and resource-usage ranking, so an app's metrics, logs and alert rules all sit under the one identifier its reconciler uses.

**Log collection.** `internal/telemetry`'s log collector reads each container's Docker log stream directly (not the json-file driver's raw files), chunks and compresses it, and indexes it for full-text search. A `LogBroadcaster` sends each line to live SSE subscribers at the same moment it is written to the store, so live tailing and historical search read the same pipe.

## Rollups and retention

Raw 15 second samples are rolled up into 1 minute and 1 hour buckets by a background job (`telemetry.Maintainer`).

- Each run computes at most `APP_METRICS_ROLLUP_MAX_BUCKETS` closed buckets per tier and commits them together with a per-tier watermark in one transaction, so an interrupted run resumes where it stopped and recomputing a bucket is idempotent.
- Counters (`http_*`) are summed, gauges are averaged.
- Queries pick a tier by range (raw up to `APP_METRICS_RAW_QUERY_MAX_RANGE`, 1 minute up to `APP_METRICS_MINUTE_QUERY_MAX_RANGE`, otherwise 1 hour), move to a coarser tier when the finer one no longer retains the range start, and fill the not yet rolled up tail from the finer tier.
- Retention uses fixed sweeps, not query-time filtering. `runMetricsRetentionSweep` and `runLogsRetentionSweep` (in `cmd/levelrail/main.go`) delete anything older than the window once per hour. The sweep interval itself is not configurable.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_METRICS_RETENTION` | 360h (15 days), 7 days on a data disk under 20 GiB, 3 days on the minimal [profile](/profiles) | Raw sample retention (Go duration string) |
| `APP_METRICS_RETENTION_1M` | 720h (30 days) | 1 minute rollup retention |
| `APP_METRICS_RETENTION_1H` | 8760h (365 days) | 1 hour rollup retention |
| `APP_LOGS_RETENTION` | 360h (15 days), shortened the same way | Log retention (same format) |
| `APP_METRICS_MAX_DB_BYTES` | 1073741824 | Live size cap for `telemetry.db`, 0 disables |
| `APP_METRICS_RAW_QUERY_MAX_RANGE` | 6h | Widest range served from raw samples |
| `APP_METRICS_MINUTE_QUERY_MAX_RANGE` | 168h | Widest range served from 1 minute rollups |
| `APP_METRICS_ROLLUP_LAG` | 30s | Delay before a bucket is closed |
| `APP_METRICS_ROLLUP_MAX_BUCKETS` | 1440 | Buckets computed per tier per run |

<Note>
When the database exceeds the size cap, the oldest tenth of the finest tier is deleted, but only rows already covered by the next tier, so raw samples that are not yet rolled up are never dropped for size. The cap measures the whole file, which also holds logs. Only metric tiers are pruned, so a database dominated by logs can stay over the cap (a warning is logged).
</Note>

## Next steps

<CardGroup cols={2}>
  <Card title="Observability" href="/observability">
    Metrics, logs and the quick start.
  </Card>
  <Card title="Alert rules and channels" href="/alert-rules-and-channels">
    Get notified, silence noise and review history.
  </Card>
  <Card title="Export and traces" href="/telemetry-export">
    OpenTelemetry presets, log drains, traces and slow queries.
  </Card>
  <Card title="API and CLI" href="/observability-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
