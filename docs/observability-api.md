---
title: "Observability API and CLI reference"
sidebarTitle: "API and CLI"
description: "Endpoints and levelrail-cli commands for metrics, logs, alert rules, notification channels and the current scope of node-local observability."
"og:url": "https://docs.levelrail.com/observability-api"
---

Use these to script metrics, logs and alerts.

## API reference

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/apps/{name}/health-score` | `read` |
| `GET` | `/api/v1/apps/{name}/metrics?metric=...&from=...&to=...&step=...&max_points=...&compare=previous` | `read` |
| `GET` | `/api/v1/apps/{name}/requests?from=...&to=...&step=...&max_points=...&compare=previous` | `read` |
| `GET` | `/api/v1/apps/{name}/investigate?from=...&to=...` | `read` |
| `GET` | `/api/v1/apps/{name}/failure-context` | `read` |
| `POST` | `/api/v1/prometheus/read` (Prometheus remote read) | `read` |
| `GET` | `/api/v1/loki/query_range` (Loki-compatible log read, see [Loki API](loki-api)) | `read` |
| `GET` | `/api/v1/databases/{name}/metrics` | `read` |
| `GET` | `/api/v1/nodes/{id}/metrics` | `root` |
| `GET` | `/api/v1/apps/resource-usage` | `read` |
| `GET` | `/api/v1/apps-metrics` | `read` |
| `GET` | `/api/v1/nodes/resource-usage` | `root` |
| `GET` | `/api/v1/nodes/{id}/capacity-forecast` | `root` |
| `GET` | `/api/v1/apps/{name}/logs?from=...&to=...&q=...&level=...&stream=...&container=...&field=...` | `read` |
| `GET` | `/api/v1/apps/{name}/logs/stream` (SSE) | `read` |
| `GET` | `/api/v1/apps/{name}/logs/download` | `read` |
| `GET` | `/api/v1/databases/{name}/logs` | `read` |
| `GET` | `/api/v1/databases/{name}/logs/stream` (SSE) | `read` |
| `GET` | `/api/v1/databases/{name}/slow-queries?from=...&to=...&limit=...&offset=...` | `read` |
| `GET` | `/api/v1/apps/{name}/log-drain` | `read` |
| `PUT` | `/api/v1/apps/{name}/log-drain` | `write` (sensitive) |
| `DELETE` | `/api/v1/apps/{name}/log-drain` | `write` (sensitive) |
| `POST` | `/api/v1/apps/{name}/alerts` | `write` |
| `GET` | `/api/v1/apps/{name}/alerts` | `read` |
| `PUT` | `/api/v1/apps/{name}/alerts/{id}` | `write` |
| `DELETE` | `/api/v1/apps/{name}/alerts/{id}` | `write` |
| `POST` | `/api/v1/apps/{name}/alerts/{id}/silence` | `write` |
| `GET` | `/api/v1/apps/{name}/alert-history` | `read` |
| `GET` | `/api/v1/alert-silences?include_expired=true` | `read` |
| `POST` | `/api/v1/alert-silences` | `write` |
| `DELETE` | `/api/v1/alert-silences/{id}` (ends the silence now, keeps it in history) | `write` |
| `GET` | `/api/v1/alert-maintenance-windows` | `read` |
| `POST` | `/api/v1/alert-maintenance-windows` | `write` |
| `PUT` | `/api/v1/alert-maintenance-windows/{id}` | `write` |
| `DELETE` | `/api/v1/alert-maintenance-windows/{id}` | `write` |
| `GET` | `/api/v1/alert-history?app=...&rule_id=...&outcome=...&event=...&since=...&limit=...` | `read` |
| `GET` | `/api/v1/notification-channels` | `read` |
| `POST` | `/api/v1/notification-channels` | `write` |
| `PUT` | `/api/v1/notification-channels/{id}` | `write` |
| `DELETE` | `/api/v1/notification-channels/{id}` | `write` |
| `POST` | `/api/v1/notification-channels/test` | `write` |
| `POST` | `/api/v1/notification-channels/{id}/test` | `write` |
| `GET` | `/api/v1/notification-channels/{id}/deliveries?limit=...&before=...` | `read` |

## CLI

<AccordionGroup>
<Accordion title="Metrics and resource usage" defaultOpen>
```bash
levelrail-cli apps health-score <name>

levelrail-cli apps metrics <name> --metric NAME [--since 1h | --from RFC3339 --to RFC3339] [--step 60s]
levelrail-cli databases metrics <name> --metric NAME [--since 1h | --from ... --to ...] [--step 60s]
levelrail-cli nodes metrics <id> --metric NAME [--since 1h | --from ... --to ...] [--step 60s]
levelrail-cli apps resource-usage
levelrail-cli nodes resource-usage
levelrail-cli nodes capacity-forecast <id>

levelrail-cli metrics query <app> --metric NAME [--since 1h | --from T --to T] [--max-points N] [--compare]
levelrail-cli metrics top [--by cpu|memory|network] [--limit N]
levelrail-cli metrics investigate <app> [--at T --window 10m | --from T --to T]
```
</Accordion>
<Accordion title="Logs and slow queries">
```bash
levelrail-cli apps logs <name> [--since 1h | --from ... --to ...] [--q PHRASE] [--tail N]
levelrail-cli apps logs <name> --follow

levelrail-cli logs search <app> [--q T] [--level L] [--container ID] [--stream S] [--field k=v]... [--since 1h] [--limit N]
levelrail-cli logs query <app> [--level L] [--since T] [--until T] [--deploy ID] [--text T] [--max-lines N] [--max-bytes N]
levelrail-cli logs failure <app>

levelrail-cli databases slow-queries <name> [--since 1h | --from ... --to ...] [--limit N] [--offset N]

levelrail-cli apps log-drain get <name>
levelrail-cli apps log-drain set <name> [--type http|syslog] [--target TARGET] [--disabled]   # only supplied flags change; a new drain needs type and target
levelrail-cli apps log-drain clear <name>
```

`apps log-drain get` also shows delivery: the last batch sent, or why batches are failing, how many
lines were lost and the command that corrects the drain. The record is kept in memory, so it reads
`no data yet` after a restart or a drain change. After `logs.drain_failing_after` failed batches in a
row (default 3) the app appears in the attention list until a batch gets through.
</Accordion>
<Accordion title="Alert rules">
```bash
levelrail-cli apps alerts list <app>
levelrail-cli apps alerts create <app> --name NAME --kind threshold --metric METRIC --comparator OP --threshold N [--for-duration 2m] [--channel-id ID]
levelrail-cli apps alerts create <app> --name NAME --kind crashloop --restart-count-threshold N --restart-window DURATION
levelrail-cli apps alerts create <app> --name NAME --kind cert_expiry
levelrail-cli apps alerts create <app> --name NAME --kind patch_status
levelrail-cli apps alerts create <app> --name NAME --kind node_disk_space
levelrail-cli apps alerts create <app> --name NAME --kind node_resource_usage
levelrail-cli apps alerts create <app> --name NAME --kind node_offline
levelrail-cli apps alerts create <app> --name NAME --kind scheduled_task_failure --scheduled-task-id ID --restart-count-threshold N
levelrail-cli apps alerts create <app> --name NAME --kind domain_health [--for-duration 2m]
levelrail-cli apps alerts create <app> --name NAME --kind control_plane_backup_stale [--for-duration 72h]
levelrail-cli apps alerts update <app> <id> [flags]   # only the flags you pass change
levelrail-cli apps alerts delete <app> <id>
# create and update also take: --severity info|warning|critical --consecutive-failures N
#   --flap-threshold N --flap-window 30m --label key=value
```
</Accordion>
<Accordion title="Silences, maintenance windows and history">
```bash
levelrail-cli alerts silences list [--all]
levelrail-cli alerts silences create --for 4h [--rule ID] [--app NAME] [--node NAME] [--kind KIND] [--severity S] [--metric M] [--label k=v] [--reason TEXT]
levelrail-cli alerts silences delete <id>
levelrail-cli alerts silence <app> <rule-id> [--for 1h] [--reason TEXT]
levelrail-cli alerts maintenance list
levelrail-cli alerts maintenance create --name NAME --cron "0 3 * * 0" --duration 2h [--tz Europe/Berlin] [--scope all|app|node] [--target NAME]...
levelrail-cli alerts maintenance update <id> [same flags]
levelrail-cli alerts maintenance delete <id>
levelrail-cli alerts history [--app NAME] [--rule ID] [--outcome OUTCOME] [--event EVENT] [--since TIME] [--limit N]
```
</Accordion>
<Accordion title="Channels and browser push">
```bash
levelrail-cli channels list
levelrail-cli channels create --name NAME --kind KIND --notify-url URL
levelrail-cli channels update <id> [flags]
levelrail-cli channels delete <id>
levelrail-cli channels test <id>
levelrail-cli channels deliveries <id> [--limit N]

levelrail-cli push-subscriptions list
levelrail-cli push-subscriptions revoke <id>
```

`--kind` accepts the 20 channel kinds listed under [Notification channels](/alert-rules-and-channels#notification-channels).
</Accordion>
</AccordionGroup>

## Scope notes

<span id="not-built-yet-deliberate-gaps" />

<Accordion title="What these views and commands do not cover">

<AccordionGroup>
<Accordion title="Metrics collectors">
- Request metrics only cover traffic that passes through this control plane's embedded Caddy (proxy and static routes). WebSocket and long-lived streams are recorded when they end, so their latency is the connection lifetime.
- Multi-node request federation reuses the `MetricsSource` interface, since remote nodes do not run their own ingress yet.
</Accordion>
<Accordion title="Node metrics">
- True host-level readings (real free/total CPU or memory) for any node other than the one running the control plane. `GET /api/v1/nodes/{id}/metrics` and `GET /api/v1/nodes/resource-usage` both sum already-collected per-container samples. A remote node's `memory_total_bytes` and `memory_available_bytes` come from its agent's host report on `nodes/resource-usage` only (not as time series), and its `disk_used_bytes` and `disk_total_bytes` stay absent rather than wrong. A future per-node agent writing host samples under the same `node:<id>` resource-ID format would show up in both endpoints automatically.
- Remote agents report their CPU core count in the host report (used by placement and the builders list as `cpu_cores`), but the node resource usage endpoint does not use it yet, so the fleet-wide `total_cpu_percent` is still a raw sum, not a percentage of fleet CPU capacity.
- Databases placed on a node do not appear in summed CPU and memory metrics.
</Accordion>
<Accordion title="CLI and API">
- Postgres slow-query parsing only captures the single log line the `duration:` entry occupies. A query long enough to wrap, or followed by a `DETAIL` or parameters line, is not stitched back together.
- The route breakdown is a bounded template of the URL path (first 3 segments, ids collapsed), not full paths, and it is not recorded for non-ingress traffic.
- The investigation timeline does not include alert fire and resolve events yet. Use `levelrail-cli alerts history`.
</Accordion>
<Accordion title="Fixed configuration and scope">
- No alert-rule-specific change history (visible only in the generic `GET /api/v1/audit-log`).
- Silences and history are global, not scoped by IAM policy on individual apps: any principal with the base `read` or `write` ability can list or create them for any app.
</Accordion>
</AccordionGroup>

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
  <Card title="Export and traces" href="/telemetry-export">
    OpenTelemetry presets, log drains, traces and slow queries.
  </Card>
</CardGroup>
