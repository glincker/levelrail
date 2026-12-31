---
title: "Custom dashboards"
description: Build your own views of metrics, logs, deploys, alerts and cost, share them, and keep them in version control.
"og:url": "https://docs.levelrail.com/custom-dashboards"
---

A custom dashboard is a named grid of widgets that you assemble yourself, against any app, database or node. Dashboards read the telemetry and resource endpoints the platform already has, so they add no new storage and no agents.

Open **Dashboard** in the sidebar. Your boards are tabs next to **Start** and **Metrics**, and the **Manage** menu creates, imports, renames, exports and deletes them. The tab you used last opens first; before that it is a board once you have apps, and Start before your first app. Old `/dashboards` links open the same board here. **New from a starter** offers three one click starters.

## Starters

| Starter | What it shows |
| --- | --- |
| App health | CPU, memory, request latency, error rate, alert status, recent deploys and a log tail for one app |
| Fleet overview | How many apps, databases, nodes and domains you run |
| Cost | Month to date spend by tag next to CPU and memory |

App based starters ask which app to read from. Every widget can be changed afterwards.

## Widgets

| Widget | Reads from | Notes |
| --- | --- | --- |
| Metric chart | app, database or node | CPU, memory, network, disk and restarts; uses the same chart as the app and node pages |
| Request latency | app | p95 latency and requests per second from ingress |
| Error rate | app | 4xx and 5xx share of requests |
| Log tail | app | Latest 50 lines in the time range, with an optional text filter |
| Deploy timeline | app | The app's latest timeline entries |
| Resource counts | whole fleet | Apps, databases, nodes and domains |
| Cost by tag | whole fleet | Top tags by month to date cost, when prices are set under Usage and cost |
| Alert status | app | How many alert rules are enabled |
| Node capacity | node | Disk and memory used |

## Layout and editing

Choose **Manage**, then **Edit board**, to change a dashboard. Each widget has buttons to move it earlier or later, to resize it (S is a quarter row, M a half row, L a full row) and to remove it. They are plain buttons, so everything works from the keyboard. **Add widget** picks the widget, what it reads from and, for charts, the metric.

The time range and the auto refresh interval (manual, 15 seconds, 30 seconds, a minute or 5 minutes) sit above the grid and are saved with the dashboard.

## Private, shared and default

- A dashboard is private to you by default.
- Turn on **Shared with everyone** to let every signed in operator see and edit it.
- A shared dashboard can belong to a project and be that project's **default**. Only one dashboard per project is the default, and the default is listed first.

Creating, changing and deleting dashboards needs the write ability, and each change is recorded in the audit log.

## Keep dashboards in git

Export writes a portable JSON document. Import validates it against the dashboard JSON Schema and creates a new dashboard, so a dashboard can be reviewed in a pull request and applied on another install.

```bash
levelrail-cli dashboards list
levelrail-cli dashboards create --template app-health --target web --name "Web health"
levelrail-cli dashboards export "Web health" > web-health.json
levelrail-cli dashboards import web-health.json --scope shared --project my-project
levelrail-cli dashboards show "Web health" --json
levelrail-cli dashboards delete "Web health"
```

Dashboards are identified by id or by name. All commands accept `--json`.

A minimal document:

```json
{
  "version": 1,
  "name": "Web health",
  "time_range": "1h",
  "refresh_seconds": 30,
  "widgets": [
    { "id": "cpu", "type": "metric_chart", "size": "M", "metric": "cpu_percent", "target": { "kind": "app", "name": "web" } },
    { "id": "logs", "type": "log_tail", "size": "L", "target": { "kind": "app", "name": "web" } }
  ]
}
```

Widget ids are lowercase letters, digits and dashes and must be unique inside a dashboard. A dashboard holds at most 40 widgets. Documents with an unknown widget type, size or field are rejected.

## YAML, import by https address and packs

Dashboards can be written as YAML or JSON. Export either format, and import either one from a file or from an https address.

```bash
levelrail-cli dashboards export "Web health" --format yaml > web-health.yaml
levelrail-cli dashboards import web-health.yaml --scope shared --project my-project
```

The same document as YAML:

```yaml
version: 1
name: Web health
time_range: 1h
refresh_seconds: 30
widgets:
  - id: cpu
    type: metric_chart
    size: M
    metric: cpu_percent
    target:
      kind: app
      name: web
  - id: logs
    type: log_tail
    size: L
    target:
      kind: app
      name: web
```

**Import by https address.** The server downloads the file, validates it against the dashboard schema and can return a preview of the document before anything is saved. The API is `POST /api/v1/dashboards/import-url` with `{"url": "https://..."}` (add `?preview=1` to preview only). It needs write ability. Only plain https addresses without a user name or password are accepted, addresses that resolve to an internal network are refused, a download takes at most 15 seconds, and the file may not exceed `dashboards.import_max_bytes` (default 262144 bytes, live setting). There is no CLI flag for the address form yet: download the file and use `dashboards import <file>`.

**Packs.** A pack is a ready made dashboard for a part of the platform. The packs shipped in this release are Kubernetes, AWS, Azure, GCP, cloud, backups, security, SLO, app reliability, app health, fleet overview and cost. A pack that lists `requires` is suggested once the matching integration or cloud account is connected, as described under [Pack requirements](#pack-requirements).

**Status and limits.** YAML and JSON handling, validation and the import refusals are covered by unit tests. The remote fetch path is tested for refusals only and has not been used against a real host, so a failed fetch from your own file host is the case to report. The packs have not been checked against live Kubernetes, Azure or Google Cloud accounts. Tracked in [issue 1848](https://github.com/glincker/levelrail/issues/1848).

## Fleet findings, certificates, backup runs and cloud resources

Four more fleet types take no target and need the read ability. They only show what the caller may read.

| Widget | Endpoint | Shows |
| --- | --- | --- |
| `security_findings` | `GET /api/v1/security/findings` | Vulnerabilities by severity, open secret scan findings and the five worst apps |
| `certs_expiring` | `GET /api/v1/security/certificates/expiring` | App certificates expiring inside the window, soonest first |
| `backup_runs` | `GET /api/v1/backups/fleet?limit=` | The newest backup runs (1 to 50) and a restore test rollup |
| `cloud_resources` | `GET /api/v1/cloud/resources` | Per connected account the count of volumes, snapshots, database clusters, cache clusters and idle suggestions, summed over the regions read and broken down per region in `regions`. By default only the account default region is read; set `dashboards.cloud_resources_regions` to `allowed` to read the account's allowed regions list, capped by `dashboards.cloud_resources_max_regions`. A region that cannot be read shows a fixed error on its own entry. An account that cannot be read shows an error on its own row. Azure and Google Cloud accounts report resource groups (Azure only), machines, disks and database servers, each capped by `cloud_inventory.max_items`. Providers without a resource endpoint yet are listed as unsupported |

Two more fleet types take no target. `quiet_apps` reads `GET /api/v1/apps-quiet` and lists apps with no deploy and no web traffic in the last `apps.quiet_days` days; an app whose traffic cannot be observed (no domain, or no traffic data) is labelled unknown. `up_next` reads `GET /api/v1/schedules` and shows the next scheduled runs.

## Pack requirements

A pack or document can list integrations it needs. `requires` lists integrations that must all be connected. `requires_any` lists integrations of which at least one must be connected. A pack that names neither is always offered. The security and backups packs name neither.

## API

| Route | Purpose |
| --- | --- |
| `GET /api/v1/dashboards` | List the dashboards you can see; `?project=` narrows to one project |
| `POST /api/v1/dashboards` | Create from a document with `scope`, `project_id` and `is_default` |
| `GET /api/v1/dashboards/{id}` | One dashboard with its document |
| `PUT /api/v1/dashboards/{id}` | Replace a dashboard |
| `DELETE /api/v1/dashboards/{id}` | Delete a dashboard |
| `GET /api/v1/dashboards/{id}/export` | The portable document |
| `POST /api/v1/dashboards/import` | Create from an exported document |
| `GET /api/v1/dashboards/templates` | The starters |

## Fleet summary endpoints

Four small read-only summaries back the fleet widget types `backups_summary`, `security_summary`, `slo_summary` and `cloud_summary`. None takes a target. Each needs the read ability and is instance wide, so members of other organizations get no access. Results are cached for a few seconds, shared between callers with the same abilities.

| Route | Returns |
| --- | --- |
| `GET /api/v1/backups/summary` | Protected and unprotected counts, last success and last failure time, the stalest newest-backup age, the latest restore drill |
| `GET /api/v1/security/summary` | Posture score and counts by severity, exposure audit counts, approval and token policy |
| `GET /api/v1/slo/summary` | Counts of `slo_burn` rules firing, paging and healthy, and the worst burning apps |
| `GET /api/v1/cloud/summary` | Connected cloud accounts per provider and status, limited to accounts you may view |

## MCP

The MCP server exposes `list_dashboards` and `get_dashboard` (read only), so an assistant can see which views an operator keeps and which resources they watch.
