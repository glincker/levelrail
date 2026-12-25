---
title: "Export logs, metrics and traces"
sidebarTitle: "Export and traces"
description: "Send telemetry to Grafana, Datadog, Axiom, Honeycomb, Better Stack or any OTLP endpoint, set up log drains, view traces and database slow queries."
"og:url": "https://docs.levelrail.com/telemetry-export"
---

Keep your data in Levelrail, or send a copy to the tool your team already uses. Start with an [export preset](#export-presets).

## Export presets

A preset turns a short provider form into the right export destinations: the endpoint for your region, the auth headers built from your secret, and sensible signals. Pick one from the dashboard, or use the CLI:

```bash
levelrail-cli observability presets
levelrail-cli observability add axiom --name prod --field dataset=levelrail --field token=env:AXIOM_TOKEN
levelrail-cli observability test prod
levelrail-cli observability list
levelrail-cli observability rm prod
```

`test` sends one synthetic log line and one metric per signal and prints either `accepted` or the exact HTTP status with a short fix for 401, 403 and 404. Credentials are stored encrypted, never returned by the API and never logged. A field written as `env:NAME` is read from that environment variable. Endpoints follow the same internal address rules as every other export destination.

The API is `GET /api/v1/observability/presets`, `GET` and `POST /api/v1/observability/exports`, `POST /api/v1/observability/exports/{id}/test` and `DELETE /api/v1/observability/exports/{id}`. Each export is a set of ordinary data export destinations named `obs/<name>/<preset>/<signal>`, so [Data export](/data-export) status and alerts apply to them too. Managing exports, including listing them, needs a root token; any other token gets a 403. The preset catalog is a plain read. The grafana-cloud, honeycomb, otlp-http presets also list a traces signal (`traces_otlp`), off by default; name `traces` in the signals list when you create the export. Spans come from the OTLP trace receiver and from deploy traces the platform records. A trace destination can filter by app and uses the same queue, batch, retry and timeout settings as logs, with no disk spool. The test endpoint sends one span named `export destination test`.

### Grafana Cloud

Fields: the OTLP endpoint of your stack (without a signal path), the instance ID and an access policy token with `logs:write`, `metrics:write` and `traces:write`. Logs and metrics are on by default; traces (Tempo) are opt-in. Unverified: the Basic auth format (instance ID as user, token as password) follows the Grafana docs but has not been tested against a live stack.

### Grafana Loki

Fields: the Loki base URL, an optional username (the Loki user or instance ID), an optional token and an optional tenant ID. Logs only. `/loki/api/v1/push` is added when the URL has no path. The username and token become a Basic `Authorization` header, which is what Grafana Cloud uses. The tenant ID is sent as `X-Scope-OrgID` for a multi-tenant self-hosted Loki. Leave the credentials blank only for a Loki you reach without auth.

```bash
levelrail-cli observability add grafana-loki --name loki \
  --field endpoint=https://logs-prod-012.grafana.net \
  --field user=123456 --field token=env:GRAFANA_LOKI_TOKEN
```

Unverified: not tested against a live Grafana Cloud stack.

### Datadog

Fields: your Datadog site and an API key. Logs are on by default. Metrics use the OTLP intake and are off by default, add them with `--signal logs,metrics`. Sites include US1, US3, US5, EU, AP1, AP2 and UK1. The metrics intake accepts delta temporality only and counters are exported as cumulative sums, so a metrics test can be rejected with a 400. Unverified: only US1 has been tested, the other site hosts follow Datadog's documented pattern.

### Axiom

Fields: a dataset that already exists, the region (`us` or `eu`) and an API token with ingest permission. Logs and metrics are on by default. Both signals are sent to the regional edge domain (`us-east-1.aws.edge.axiom.co` or `eu-central-1.aws.edge.axiom.co`; logs to `/v1/ingest/<dataset>`, existing targets keep their saved URL). Metrics also use the `x-axiom-metrics-dataset` header and need a metrics dataset.

### Honeycomb

Fields: the region (`us` or `eu`), an ingest key and, for Classic environments only, a dataset. Logs and metrics are on by default.

### Better Stack

Fields: the ingesting host and the token of an HTTP source, both shown in the source settings. Only logs are exported by this preset. A 403 means the token or host is wrong.

### Generic OTLP/HTTP

Fields: the base endpoint of any OTLP/HTTP collector, plus an optional auth header name and value. Logs go to `/v1/logs` and metrics to `/v1/metrics`. Status 400 is permanent, 413 means the payload is too large, and 429, 502, 503 and 504 are retried.

## Exporting to OpenTelemetry

Metrics and logs can be pushed to an OTLP/HTTP collector, opt-in per destination. Pull-based, node-local collection stays the default and nothing leaves the node until you add a destination. The export set includes per-app container metrics, platform self metrics (reconcile lag, deploy duration and queue depth, agent connections) and container logs. See [Data export](/data-export#otlp-logs) and `levelrail-cli otel destinations`.

## External log drains

`PUT /api/v1/apps/{name}/log-drain` forwards an app's container log stream to an external HTTP endpoint or syslog target. The drain is in addition to, never instead of, the node-local store: it taps the same `LogBroadcaster` a live SSE viewer subscribes to.

- Configure it from the app's log-drain card in the dashboard, or with `levelrail-cli apps log-drain set`.
- Clearing a drain (`DELETE`) stops the external forward only. Historical search and live tail on this control plane are unaffected either way.

### Send the lines a drain missed

A batch the receiver does not accept is not retried by the live drain. Levelrail remembers the time of the first and last lost line of each hole, and the app's Integrations page offers to send the stored lines of those times again.

```sh
levelrail-cli apps log-drain missed web
levelrail-cli apps log-drain resend web --dry-run
levelrail-cli apps log-drain resend web --yes --wait
levelrail-cli apps log-drain resend web --since 2026-01-02T14:00:00Z --until 2026-01-02T17:00:00Z --yes
levelrail-cli apps log-drain resend web --status
levelrail-cli apps log-drain resend web --stop
```

- Lines go only to the drain saved on the app. A run stops when that drain changes, the app is protected, or the person who started it loses the right to.
- Some lines of a hole may have arrived, so the receiver can store them twice. A run that stopped and is continued starts again at the time of the first unsent line, so lines that share that time can arrive twice too.
- Only lines written since the app was created are sent, and a start sends the range its plan showed.
- Only stored lines can be sent. Lines older than the log retention, trimmed by a log budget, or dropped by a log rule are gone.
- Holes are kept in memory. After a restart of the control plane, give the range with `--since` and `--until`.
- Some receivers refuse old lines. The run then stops at the first batch and shows why.
- `--stop` ends a running resend. It needs the same right as starting one.
- Settings `logs.drain_resend_pause` and `logs.drain_resend_max_lines` pace a run.
- Starting a run needs `write:sensitive` on the app and is not available to agent tokens.

## Traces

Apps can send OpenTelemetry traces to the control plane and read them as waterfalls on the app's Traces page. See [Tracing](/tracing).

Apps can also report errors with any Sentry SDK and read them as grouped issues tied to deploys. See [Error tracking](/error-tracking).

## Database slow query log

`GET /api/v1/databases/{name}/slow-queries` returns structured slow-query entries (timestamp, duration, query text, rows examined where the engine reports it). Default `limit` is 100.

| Engine | Source | Notes |
| --- | --- | --- |
| Postgres | `log_min_duration_statement` is always set on the container (default 1000ms), so statements at or above it are logged as `duration: N ms  statement: ...` into the container log stream. The handler reads them from the log store. | No rows-examined count. |
| MySQL | The built-in slow query log is enabled (`slow-query-log=1`, `long-query-time` from the same threshold), writing a file in the container's data directory. The handler execs into the running container and reads the last 4,000 lines. | Needs exec support configured on the control plane (same as `apps/{name}/exec`), otherwise 501. |
| Redis, MongoDB, MariaDB, KeyDB, Dragonfly, ClickHouse | Not supported | Returns 400. |

<Note>
The threshold is control-plane-wide, not per database: `APP_DATABASE_SLOW_QUERY_THRESHOLD_MS` (default 1000). Changing it takes effect on the database's next reconcile (container recreate).
</Note>

<Accordion title="Why MySQL reads a file instead of the log stream">
MySQL 8's FILE log sink cannot reliably open `/dev/stderr` from inside a container (it fails with `Could not use /dev/stderr for logging`), so there is no working Docker-log-stream source for this engine. The handler uses the same `docker.Runtime.Exec` primitive backups already use to run `pg_dump` and `mysqldump`. Redis's SLOWLOG is a live-server command against an in-memory ring buffer, not something that appears in log output, so it is not planned for this endpoint.
</Accordion>

## Next steps

<CardGroup cols={2}>
  <Card title="Observability" href="/observability">
    Metrics, logs and the quick start.
  </Card>
  <Card title="Alert rules and channels" href="/alert-rules-and-channels">
    Get notified, silence noise and review history.
  </Card>
  <Card title="Metrics, capacity and retention" href="/metrics-reference">
    What is collected, how long it is kept, and capacity.
  </Card>
  <Card title="API and CLI" href="/observability-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
