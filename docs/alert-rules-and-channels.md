---
title: "Alert rules and notification channels"
sidebarTitle: "Alert rules and channels"
description: "Create alert rules, silence noise, review alert history, set SLO burn-rate alerts and send notifications to email, Slack, Discord, webhooks or push."
"og:url": "https://docs.levelrail.com/alert-rules-and-channels"
---

Create a rule, point it at a [notification channel](#notification-channels), and send a test. Everything else here is tuning.

## Alert rules

Rules of every kind live in one table (`alert_rules`). The evaluation loop (`internal/alerting.Engine`) runs every 30 seconds (`alertEvaluationInterval`, fixed, not env-configurable).

Each rule tracks its own pending and firing state and notifies only on transitions (firing or resolved), never on every tick it stays in the same state. That way people do not learn to ignore repeated alerts.

<Accordion title="Rule kinds and their configuration" defaultOpen>

| Kind | Scope | What it watches | Key fields |
| --- | --- | --- | --- |
| `threshold` | one app's own metric, or a linked database's | latest value of `metric` vs `threshold`, debounced by `for_duration` | `metric`, `comparator` (`>`, `<`, `>=`, `<=`), `threshold`, `for_duration`, optional `resource_id` `database:<name>` |
| `crashloop` | one app | container restarts within a rolling window | `restart_count_threshold`, `restart_window` |
| `slo_burn` | one app | error budget burn rate over the app's ingress request metrics, see [SLO burn-rate alerts](#slo-burn-rate-alerts) | `slo` (target, optional latency limit) |
| `scheduled_task_failure` | one app's own scheduled task | consecutive failed runs of one task | `scheduled_task_id`, `restart_count_threshold` (reused as the failure-count threshold) |
| `scheduled_task_missed` | one app's own scheduled task | consecutive skipped occurrences of one task | `scheduled_task_id`, `restart_count_threshold` (default 1) |
| `scheduled_task_running_long` | one app's own scheduled task | a run in flight past its warning threshold | `scheduled_task_id` |
| `domain_health` | one app's own domains | a DNS check gone bad (not resolving, or resolving somewhere else) on any of the app's configured domains | `for_duration` (optional debounce) |
| `domain_not_resolving` | every domain, or one app's | a domain whose DNS check has found no record for the whole window | `for_duration` (default 30m) |
| `domain_traffic_drop` | one app's domains, or one domain (`domain:<name>`) | requests in the last window below a percentage of the same window a day earlier, only when that baseline is large enough | `for_duration` (window, default 1h), `threshold` (percent, default 50), `restart_count_threshold` (minimum baseline requests, default 20) |
| `parked_domain_cert_expiry` | platform-wide | a parked domain whose certificate has fewer days left than the threshold | `threshold` (days, default 14) |
| `domain_registration_expiry` | platform-wide | a domain you serve is within the threshold of its registrar expiration (public RDAP lookup) | `threshold` (days, default 30) |
| `backup_missing` | one database (platform-wide) or one app's own volume | last successful backup trailing its own cron schedule's expected interval by more than a grace period | `backup_resource_kind` (`database` or `volume`), `backup_database_name` or `backup_service_name`/`backup_volume_name`, `for_duration` (reused as the overdue grace period, default 6h) |
| `backup_duration` (**Backup taking too long**) | databases and volumes (platform-wide) | the newest successful backup took much longer than the median of the ones before it | settings `backup.duration_regression_percent` (100, 0 off), `backup.duration_regression_min_seconds` (60), `backup.duration_regression_baseline` (5) |
| `replica_lag` (**Database copy lag**) | every read copy (platform-wide) | a copy's replay lag is past the limit (an unknown lag does not count) | setting `databases.replica_lag_alert_seconds` (300, 0 off) |
| `volume_usage` | every app volume on every node, one rule seeded by default | any of: used at or above `volumes.usage_alert_percent` of its budget (else of the node disk); projected full within `volumes.forecast_warn_days`; growth above `volumes.growth_alert_per_day`; no fresh sample; a scheduled volume backup older than `volumes.backup_stale_intervals` intervals. Fires once, resolves when all clear | none; the thresholds are runtime settings |
| `cert_expiry` | platform-wide | every stored TLS certificate approaching or past expiry, or stuck mid-renewal | none required |
| `cert_expiring` | platform-wide, or one hostname | any certificate whose expiry falls within the window | `threshold` (days, default 14), `resource_id` `domain:<name>` to watch one hostname |
| `cert_renewal_stalled` | platform-wide | a renewal that has not moved the certificate's expiry for the stalled threshold (`APP_CERT_RENEWAL_STALLED_THRESHOLD`, default 6h), or an ACME failure that has persisted that long | none required |
| `patch_status` | platform-wide | every node's pending OS security patch count | none required (threshold is a control-plane default or env var, not a rule field) |
| `node_disk_space` | platform-wide | every node's disk-used percentage | none required |
| `node_resource_usage` | platform-wide | every node's summed placed-container CPU and memory | none required |
| `node_cpu` | platform-wide | every node's summed placed-container CPU percent, firing after `nodes.alert_sustained_intervals` evaluations in a row over the node's limit | none required |
| `node_memory` | platform-wide | every node's used host memory percent, with the same sustained-interval rule | none required |
| `node_offline` | platform-wide | any node whose status is offline (agent stopped heartbeating); resolves when all are back | none required |
| `node_cert_expiring` | platform-wide | any node's agent certificate inside the warning window (renewal failing) or expired; revoked nodes are left out (see [agent certificates](/node-security-and-upkeep#agent-certificates-renewal-and-re-enrollment)) | `for_duration` (optional, overrides `APP_NODE_CERT_EXPIRY_WARNING`, default 21 days) |
| `control_plane_backup_stale` | platform-wide | the newest control plane self-backup snapshot (see [control plane backup](/control-plane-backup)) being older than a maximum age; quiet when scheduled backups are disabled or no snapshot exists yet | `for_duration` (reused as the maximum age, default 3d) |
| `restore_drill_failed` | platform-wide | a resource's latest restore drill is failed (see [backups and storage](/backups-and-storage)) | none required |
| `log_archive_stale` | platform-wide | a log archive policy's last run failed, or it has not succeeded within a maximum age (see [log archive](/log-archive)) | `for_duration` (reused as the maximum age, default three intervals, at least 2h) |
| `audit_chain_broken` | platform-wide | the newest scheduled audit chain verification found a break, and names the first bad sequence number (interval: `audit.verify_interval_minutes`, 0 turns it off; see [audit log](/audit-log)) | none required |
| `version_skew` | platform-wide | the running build is behind the latest release on the configured update channel | none required |
| `budget_threshold` | platform-wide | any project or team budget is at its warning level, over its limit or forecast to overrun this month | none required, see [usage and cost](/usage-and-cost) |

</Accordion>

<Note>
Three more domain kinds are planned and not evaluated yet: `dns_drift` (records differ from the last known state), `zone_not_delegated` (a zone's delegation is not active after a window) and `proxy_route_error` (a proxy route write or reachability check fails). A rule with one of these kinds is rejected today.
</Note>

### Threshold rules on a linked database

The `db_` metrics (`db_connections_total`, `db_connections_max`, `db_cache_hit_percent`, `db_long_running_queries`) are recorded for databases, not apps, so a plain app rule on one never fires. Point the rule at a database the app links. In the dashboard, pick a `db_` metric and then choose the database under **Watch**. From the CLI:

```bash
levelrail-cli apps alerts create web --name db-connections --kind threshold \
  --database pg --metric db_connections_total --comparator ">" --threshold 80 --for-duration 5m
levelrail-cli apps alerts update web <rule-id> --database ""   # watch the app again
```

In the API, set `resource_id` to `database:<name>`. A database the app does not link is rejected.

### Copy rules to other apps

**Copy to apps** in an app's alert rules adds its rules to the apps you pick and shows what was added or skipped for each. A rule is skipped when the target already has one with the same name and kind, when it is tied to the source app's domain, scheduled task or volume, or to a database, or when the target cannot use its notification channel. You need read on the source app and write on each target.

The API is `POST /api/v1/apps/{name}/alerts/copy` with `{"targets": ["api"], "dry_run": true}`. The MCP tool is `copy_alert_rules`.

### Platform-wide rules and thresholds

Platform-wide rules are created through an app's `/apps/{name}/alerts` URL, but that URL only decides where the rule is listed. The rule evaluates every certificate, node, or disk across the entire control plane regardless of which app created it.

Thresholds have defaults and can be overridden per control plane, not per rule.

| Signal | Default | Env var |
| --- | --- | --- |
| Cert expiry warning window | 14 days | none |
| Patch status | 1 pending security patch | `APP_ALERT_PATCH_STATUS_THRESHOLD` |
| Node disk space | 90% used | `APP_ALERT_NODE_DISK_SPACE_THRESHOLD_PERCENT` |
| Volume usage | 90% of budget or node disk | settings `volumes.usage_alert_percent`, `volumes.size_budgets`, `volumes.forecast_warn_days`, `volumes.growth_alert_per_day`, `volumes.backup_stale_intervals`, `volumes.usage_sample_interval` |
| Node CPU | 80% | `APP_ALERT_NODE_CPU_THRESHOLD_PERCENT` |
| Node memory | 4 GiB | `APP_ALERT_NODE_MEMORY_THRESHOLD_BYTES` |
| Domain health check interval | built-in default | `APP_ALERT_DOMAIN_HEALTH_CHECK_INTERVAL` |
| Backup missing grace period | 6h | `APP_ALERT_BACKUP_MISSING_GRACE_PERIOD` (or per rule via `for_duration`) |

#### Node pressure thresholds, live and per node

`node_cpu`, `node_memory` and `node_disk_space` read their limits from runtime settings, so a change applies on the next evaluation without a restart. Env vars only seed the first value.

| Setting | Default | Seeded from |
| --- | --- | --- |
| `nodes.alert_cpu_percent` | 85 | `APP_ALERT_NODE_CPU_PERCENT` |
| `nodes.alert_memory_percent` | 90 | `APP_ALERT_NODE_MEMORY_PERCENT` |
| `nodes.alert_disk_percent` | 90 | `APP_ALERT_NODE_DISK_SPACE_THRESHOLD_PERCENT` |
| `nodes.alert_sustained_intervals` | 3 | `APP_ALERT_NODE_SUSTAINED_INTERVALS` |

A node can override any of the three percents, for example a build node that runs hotter than an edge node. Set it on the node page (Alert thresholds card), with `lrail nodes thresholds set <id> --cpu 95`, or with `PUT /api/v1/nodes/{id}/thresholds`. Values are whole percents from 1 to 100; `default` (CLI) or `null` (API) goes back to the platform value. A rule fires once when a node stays over its limit and resolves once when every node is back under it.

The node metrics endpoint also takes `range=15m|1h|6h|24h|7d` as a short form of `from`.

<Accordion title="Backup missing rule logic">
The `backup_missing` rule has no cadence logic of its own. It reads the same `backup_schedule` cron expression and `backup_history` rows that `internal/backup.Scheduler` uses, computes the expected interval from the cron expression (`kit/cronexpr`), and fires once the last succeeded attempt is older than that interval plus a grace period.

- A target with attempts but no success in the lookback fires, anchored to its oldest attempt (a silently-failing backup reads the same as one that stopped).
- A target with no schedule or no history yet stays quiet on day one.
</Accordion>

### Crashloop handling

**Alert attachment.** A firing `crashloop` rule attaches the last 200 lines of the crashlooping container's logs (from the last 15 minutes, see `crashloopLogLines` and `crashloopLogLookback` in `internal/alerting/engine.go`) to the notification. No API endpoint reconstructs those exact lines after the fact: `GET /api/v1/apps/{name}/failure-context` returns the current tail, and `AlertRulesPanel` links to the app's log view.

**Restart backoff.** The reconciler does not restart a container that keeps exiting on every Docker event.

- The first restart is immediate. Each further restart of the same container waits twice as long as the last: `APP_RESTART_BACKOFF_BASE` (default `5s`), doubling up to `APP_RESTART_BACKOFF_MAX` (default `2m`).
- The delay starts over once the container has stayed up for `APP_RESTART_BACKOFF_RESET` (default `10m`).
- While waiting, the app's `Ready` condition is `False` with reason `CrashLoopBackOff` and a message such as `keeps exiting (2 restarts), next restart in 9s`. `levelrail-cli apps status <name>` shows it.
- Set `APP_RESTART_BACKOFF_BASE=0` to restore restart-immediately behavior.
- The backoff is in memory, so a control plane restart clears it.

<Note>
The 2 minute maximum keeps a crashlooping app above the usual crashloop rule threshold (3 restarts in 10 minutes), so the rule keeps firing instead of resolving between restarts.
</Note>

### Auto-rollback

Alerts notify. By default they do not fix anything, and a failed deploy keeps retrying the same bad image until you step in (the reconciler is level-triggered, never edge-triggered). Auto-rollback is the escape hatch: it is opt-in, per app, and off by default.

<Tabs>
<Tab title="On crashloop">
```bash
levelrail-cli apps auto-rollback enable <app>
levelrail-cli apps auto-rollback status <app>
levelrail-cli apps auto-rollback disable <app>
```

Dashboard: the app's Deploys tab has an "Auto-rollback on crashloop" toggle above the deploy history list.

Once enabled, the first time a `crashloop` rule for that app transitions to firing, the control plane redeploys the most recent successful deploy attempt's image that differs from the current (crashlooping) one. It uses the same trigger path as the dashboard's "Rollback to this build" button and `apps rollback` (`POST /api/v1/apps/{name}/deploys`). The resulting deploy attempt shows in deploy history with source `auto_rollback`.
</Tab>
<Tab title="On SLO burn">
Three modes rather than on/off:

```bash
levelrail-cli apps auto-rollback-slo-burn set <app> auto             # roll back immediately, same as crashloop
levelrail-cli apps auto-rollback-slo-burn set <app> dry_run          # log what would have rolled back, never deploy
levelrail-cli apps auto-rollback-slo-burn set <app> pause_for_human  # open a pending deploy approval instead of deploying directly
levelrail-cli apps auto-rollback-slo-burn set <app> off              # default
levelrail-cli apps auto-rollback-slo-burn status <app>
```

Dashboard: the app's Deploys tab has an "Auto-rollback on SLO burn" mode selector next to the crashloop toggle.

- `auto` rolls back through the same `TriggerImageDeploy` path on the rule's pending-to-firing transition (and again if a genuinely new bad deploy lands while the rule stays continuously firing).
- `dry_run` never deploys. It records a `slo_burn_would_rollback` event in [alert history](#alert-history) so you can see what would have happened before turning `auto` on.
- `pause_for_human` opens a pending entry in `GET /api/v1/deploy-approvals` (the same queue a protected-environment deploy uses), so a teammate approves or rejects the rollback. It shows on the app's Deploys tab and the cross-app `/approvals` page.
</Tab>
</Tabs>

Guardrails, same for both:

- Fires at most once per crashloop (or firing) episode, because it only runs on the rule's pending-to-firing transition.
- If there is no older successful image to fall back to (never deployed before, or already at the oldest recorded image), it does nothing and leaves the alert to notify alone.
- Independent of the rule's own notification, which fires either way.

## Silences, maintenance windows, and noise control

Everything in this section sits between rule evaluation and notification. A rule keeps evaluating, keeps its own firing state, and is always recorded in [alert history](#alert-history). These controls decide only whether a notification goes out.

| Control | What it does |
| --- | --- |
| `for_duration` | Keeps a rule pending until its condition has held that long (threshold, domain health and other debounced kinds) |
| Consecutive failures | Condition must be true on N evaluation ticks (30 seconds apart) in a row. Per rule `consecutive_failures`, or `APP_ALERT_CONSECUTIVE_FAILURES` (default `1`, meaning off) |
| Silence | Mute matching alerts for a bounded time |
| Maintenance window | A recurring silence |
| Node-down inhibition | One node-offline alert instead of one per app |
| Flapping | Notify once with a summary, then hold |
| Grouping | Combine firing alerts into one message |
| Channel rate limit | Cap notifications per channel |

<Accordion title="Silences">
A silence has matchers (rule IDs, apps, nodes, rule kinds, severities, labels), a start and end, a creator and a reason.

- Every matcher you give must match. A list inside one matcher matches any of its entries.
- A silence needs at least one matcher, so it can never mute everything by accident.
- You can silence apps you can change. A silence that is not tied to named apps, or to rules of those apps, needs root. See [Who can mute what](/alerts#who-can-mute-what).
- Silences last at most 90 days. One that ends early (`End now`, `alerts silences delete`) is kept as history, as are expired ones.
- App matchers apply to app-scoped rules (threshold, crashloop, scheduled task, domain health, backup missing). Platform-wide rules such as certificate expiry have no app and are matched by rule ID, kind, severity or label.
- Node matchers apply to apps placed on that node (by node name or ID).
- Rules carry an optional `severity` (`info`, `warning`, default `warning`, or `critical`) and `labels` for silences to match on.
- If a rule fires while silenced and is still firing when the silence ends, the held notification is sent then. If it resolves while silenced, no "resolved" message is sent for a firing you never heard about. Both cases are recorded in history.

**Quick silence.** Silence one rule for 1h, 4h or 24h from the rule's row, from the dashboard's Recent alerts card, with `levelrail-cli alerts silence <app> <rule-id> --for 4h`, or with the `silence_alert_rule` MCP tool.
</Accordion>

<Accordion title="Maintenance windows and node-down inhibition">
**Maintenance windows** are a recurring silence: a 5-field cron expression for each start, a duration, and an IANA timezone, applied to all alerts, a set of apps, or a set of nodes. The cron is evaluated on the wall clock in that timezone, so "03:00 Europe/Berlin" stays at 03:00 across daylight saving changes and the window keeps its nominal length. Windows are listed with whether they are active now and their next start. A window for named apps needs write access to each of them, and a window for everything or for nodes needs root.

**Node-down inhibition.** While a node is offline, alerts of apps placed on it are held (recorded as `inhibited`). Held alerts are released if the app is still firing after the node returns. Platform-wide rules, including the node-offline rule itself, are never inhibited.
</Accordion>

<Accordion title="Flapping, grouping and rate limits">
**Finding noisy rules.** The Tuning tab and `levelrail-cli alerts tune` list rules that flap or fire too often and test a better limit on past readings. See [How do I tune a noisy alert rule?](/alerts#how-do-i-tune-a-noisy-alert-rule).

**Flapping.** A rule that fires more than `flap_threshold` times inside `flap_window` (defaults `APP_ALERT_FLAP_THRESHOLD=5`, `APP_ALERT_FLAP_WINDOW=30m`; `0` disables) is marked flapping. It notifies once with a summary, further fires and resolves are held (recorded as `flapping`), and one "stable" message is sent when its fires drop to half the threshold. Per-rule overrides: `flap_threshold`, `flap_window`.

**Grouping and deduplication.** With `APP_ALERT_GROUP_WINDOW` set (for example `2m`; default off), firing alerts for the same delivery target and app are buffered and sent as one message listing every alert with a count. A rule that fires twice in the window counts once, and a fire that resolves before the window closes sends nothing. Buffered alerts are flushed on shutdown.

**Per-channel rate limit.** At most `APP_ALERT_CHANNEL_RATE_LIMIT` notifications (default `30`; `0` disables) per `APP_ALERT_CHANNEL_RATE_WINDOW` (default `10m`) go to one channel. Excess notifications are recorded as `ratelimited`. Deploy notifications are not counted.
</Accordion>

<Note>
All noise state except silences, windows and history is in memory. A control plane restart forgets pending groups, streaks, flap counters and held notifications. Rule firing state itself is persisted, so a still-firing rule does not re-notify after a restart.
</Note>

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_ALERT_CONSECUTIVE_FAILURES` | `1` | Ticks a condition must hold before firing (per rule: `consecutive_failures`) |
| `APP_ALERT_FLAP_THRESHOLD` | `5` | Fires within the window that mark a rule flapping (per rule: `flap_threshold`) |
| `APP_ALERT_FLAP_WINDOW` | `30m` | Flapping window (per rule: `flap_window`) |
| `APP_ALERT_GROUP_WINDOW` | off | How long firing alerts are buffered into one message |
| `APP_ALERT_CHANNEL_RATE_LIMIT` | `30` | Notifications per channel per rate window |
| `APP_ALERT_CHANNEL_RATE_WINDOW` | `10m` | Rate limit window |
| `APP_ALERT_HISTORY_RETENTION` | `30d` | How long alert history is kept |

## Route alerts to the right channel

Routing rules send an alert to a channel based on what it is about, so you do not attach the same channel to every rule. Open **Alerts** and choose the **Routing** tab.

A route matches on any of app, project, team, severity and kind, and names one channel. Empty fields match everything. Routes are checked in order, and the first match wins unless that route is set to continue. A rule's own channel still gets the alert. A default route is used only when neither the rule's channel nor any matched route would reach anyone. A project channel carries only that project's app alerts.

To script it, use `/api/v1/alert-routes` (read to list, write to change). `GET /api/v1/alert-routes/preview` shows where an alert would go before one fires.

Firing messages for an app can also carry two links: the logs for the firing window, and the nearest deploy if there was one. They open your dashboard, so they are handy from a phone.

## Alert history

Every state change and notification decision is recorded: the rule, app, node, severity, the event (`fired`, `resolved`, `flapping`, `flap_ended`, plus `slo_burn_would_rollback` for auto-rollback on SLO burn's `dry_run` mode), and the outcome.

| Outcome | Meaning |
| --- | --- |
| `sent` | The notification was delivered |
| `failed` | Delivery failed; the error is stored |
| `silenced` | A silence or maintenance window matched (`silence_id` names it) |
| `inhibited` | The app's node was offline |
| `grouped` | Folded into one grouped message, or resolved before its group was sent |
| `ratelimited` | The channel rate limit was reached |
| `flapping` | Held because the rule is flapping |
| `skipped` | The rule or its channel is disabled, or (on a `slo_burn_would_rollback` event) `dry_run` mode logging what it would have done |

Where to see it:

- Dashboard: per app on `/apps/{name}/alerts`, and globally on `/alerts` (with outcome and event filters).
- CLI: `levelrail-cli alerts history`.
- API: `GET /api/v1/alert-history`.
- MCP: `list_alert_history`.

Entries are pruned after `APP_ALERT_HISTORY_RETENTION`. Who created, changed or removed a silence, window or rule is recorded separately in the generic audit log (`GET /api/v1/audit-log`), which covers every write request.

## What changed before an alert

Every firing app alert, its history entry, `diagnose` and the dashboard alert rows show what changed on the app in the last 30 minutes: deploys (with digest and who), rollbacks, config, domain, scaling and load balancer changes, freeze and maintenance events, and env or secret key names (never values). They come from the app event log, deploy attempts and the audit log, merged newest first by `internal/changes`.

The most recent change that took effect before the alert (a deploy, rollback, config, env, secret, domain, scaling or load balancer change) is tagged **Likely cause**. It is a heuristic: the nearest earlier change, not a proven culprit, and it never picks a restart, freeze or maintenance event or a failed deploy.

<Tabs>
<Tab title="Notifications">
Webhook, Slack, Discord, Telegram, email and the rest carry the top 5 changes, an "and N more" line and a link to the app's alerts page. The generic webhook adds `recent_changes` and `changes_link` fields. Discord and PagerDuty messages are capped to their receiver limits with the changes section kept.
</Tab>
<Tab title="API">
- `GET /api/v1/apps/{name}/changes?until=&window=` returns the list.
- `GET /api/v1/alert-history?include=changes` attaches it to fired entries.
- `GET /api/v1/apps/{name}/diagnose` includes it as `recent_changes`.
</Tab>
<Tab title="CLI and MCP">
- CLI: `levelrail-cli apps diagnose <app>` and `levelrail-cli alerts history --changes`.
- MCP: `diagnose_app_failure`, and `list_alert_history` with `include_changes`.
</Tab>
<Tab title="Dashboard">
Expand a fired row in the alert history or the dashboard's recent alerts card. Firing rules on an app's alerts page show the block inline.
</Tab>
</Tabs>

| Env var | Default | Meaning |
| --- | --- | --- |
| `APP_ALERT_CHANGE_WINDOW` | `30m` | How far back changes are collected |
| `APP_ALERT_CHANGE_MAX` | `20` | Cap on entries kept per alert |
| `APP_DASHBOARD_URL` | unset | Base URL for notification links; falls back to `http://<APP_PUBLIC_HOST>:<port>`, and with neither set no link is added |

## SLO burn-rate alerts

A `slo_burn` rule watches a request-based SLO over the app's ingress request metrics: availability (requests without a 5xx) or latency (requests under a limit, rounded down to the nearest histogram bound), with a target such as 99.9 over a 30 day budget window.

It uses the multiwindow multi-burn-rate method: a tier fires only when the burn rate is at or above its factor over both its long and its short window, so a brief blip does not page and a real outage does. Burn rate is how many times faster than sustainable the error budget is being spent.

| Tier | Factor | Windows | Severity |
| --- | --- | --- | --- |
| `page_fast` | 14.4x | 1h and 5m | critical (page) |
| `page_slow` | 6x | 6h and 30m | critical (page) |
| `ticket_fast` | 3x | 1d and 2h | warning (ticket) |
| `ticket_slow` | 1x | 3d and 6h | warning (ticket) |

An app with no traffic, or fewer than `APP_SLO_MIN_REQUESTS` requests in a tier's long window, never fires. An app newer than a window is judged on the traffic it has. Hysteresis, silences and maintenance windows apply as for any rule.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_SLO_<TIER>_FACTOR`, `_LONG`, `_SHORT` | table above | Per-tier override (`<TIER>` is `PAGE_FAST`, `PAGE_SLOW`, `TICKET_FAST` or `TICKET_SLOW`) |
| `APP_SLO_WINDOW` | `720h` | Error budget window |
| `APP_SLO_MIN_REQUESTS` | `10` | Minimum requests in a tier's long window |
| `APP_SLO_EVAL_INTERVAL` | `1m` | Evaluation interval |

- Create with `levelrail-cli apps alerts create <app> --name NAME --kind slo_burn --slo 99.9` (add `--slo-latency-ms 300` for a latency SLO), or from the Create rule dialog, which previews the error budget remaining and the current burn rates live.
- Preview without creating a rule: `levelrail-cli apps alerts slo <app> [--slo 99.9]`, `GET /api/v1/apps/{name}/slo-preview`, or the `get_slo_status` MCP tool.
- An app with traffic and no SLO rule gets a suggestion on its alerts page to create a default 99.9% availability SLO.

On the app's Alerts section, each `slo_burn` rule has a card: the error budget remaining for the window, a status (healthy, burning, paging, or no traffic) and the burn rate of each alert tier, computed from the app's ingress request metrics exactly as the rule evaluates them (`GET /api/v1/apps/{name}/slo-preview`, `levelrail-cli apps alerts slo`).

## Reboot, restart and new release notices

Both are off until you choose channels. Only enabled server wide channels receive them.

- Reboot or restart: one message once the server or control plane is back, with the downtime and the apps that did not come back. It waits `outage.notify_settle` (default 5m) so apps have time to start. Internet uplink losses are not sent.
- New release: one message for each new release. Choosing a channel also turns the periodic release check on.

Pick channels on the Homelab page (reboot or restart) and under Settings, Updates (new release), or from the CLI with channel ids:

```bash
levelrail-cli settings runtime set outage.notify_channels <channel-id>
levelrail-cli settings runtime set updates.release_notify_channels <channel-id>,<channel-id>
```

## Default certificate expiry alerts

The seeded `Certificate expires within N days` rules (14, 7, 3 and 1 days) are tuned to stay quiet:

- One alert per certificate. When a certificate matches several windows, only the tightest window notifies. Wider windows resolve silently, and severity rises as time runs out.
- Certificates the platform handles itself are skipped: the internal self-signed certificate used for local, sslip and dev hosts, and ACME certificates whose automatic renewal is not yet overdue. You are alerted when renewal is failing, stalled or overdue, or when the certificate is inside the last-resort window.
- Notify once when the state changes, then at most one reminder per interval until the certificate is renewed, which resolves the alert on its own.
- The default destination is the Inbox and the dashboard. Email and other channels are opt-in per rule. The Inbox card shows the domain, issuer, time left and why, with a `Renew now` or `Check DNS and retry` button, a `Connect a notification channel` button when no channel exists, and an `Also email me` toggle that is available only when an email provider is connected and your address is verified.
- Opt-in emails carry the same facts plus buttons that open the domain page, the Inbox and notification settings. The buttons need a public dashboard address (`APP_DASHBOARD_URL` or `APP_PUBLIC_HOST`); without one the email has no links. Links open pages only, the fix still needs a signed-in click.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DEFAULT_ALERT_CERT_DAYS` | `14,7,3,1` | Windows seeded on first boot |
| `APP_ALERT_CERT_LAST_RESORT_HOURS` | `72` | Alert regardless of renewal state inside this window |
| `APP_ALERT_CERT_REMINDER_INTERVAL` | `24h` | Minimum gap between reminders |
| `APP_ALERT_CERT_RENEW_RATIO` | `0.333` | Fraction of lifetime left at which the ingress renews |

API: `GET` and `PUT /api/v1/alert-defaults/cert-expiry/email` read and set the email opt-in.

## What messages say

- A deploy message carries the short commit, the author, the app's first domain and a link to the deploy, when each is known. The first success after a failed deploy says `(recovered)`.
- A resolved alert says how long it fired and, for an app rule, links to the app's alerts.
- The daily digest links to the inbox and the weekly summary to the status page. Digest times are UTC.
- Dashboard links appear only when a dashboard URL is configured.

## Alert templates

An app's alerts page has an "Add recommended rules" button with an app type (web, worker, database). A web app gets crash loop, 5xx rate above 5%, p95 above 1s, CPU above 90% and a 99.9% availability SLO; workers and databases get crash loop and CPU. Rules that already exist by name are skipped, so it is safe to press twice. The new rules notify the first connected channel.

- CLI: `levelrail-cli apps alerts template <app> --profile-type web [--channel ID]`
- API: `GET /api/v1/alert-templates`, `POST /api/v1/apps/{name}/alerts/apply-template`

## Notification channels

Channels are global destinations you connect once (Settings -> Notification channels). Attach them to alert rules by `channel_id` instead of retyping webhook URLs on every rule.

**Supported kinds** (20, mapped to payload builders in `internal/alerting/notify.go`): `generic`, `slack`, `discord`, `telegram`, `email`, `pushover`, `pagerduty`, `teams`, `resend`, `ntfy`, `gotify`, `mattermost`, `lark`, `rocketchat`, `opsgenie`, `webex`, `googlechat`, `matrix`, `zulip`, `webpush`.

An installed [notification plugin](/plugins#use-it-as-an-alert-channel) adds the kind `plugin:<name>`, where `notify_url` holds the credential the plugin needs. Test sends and deploy notices go through the plugin.

For most kinds, `notify_url` is a webhook URL. A few pack credentials into that one field (Pushover's user key and app token, PagerDuty's routing key). Two are exceptions:

- `email` sends through the control plane's SMTP sender (Settings -> Email, or `APP_SMTP_HOST`, `APP_SMTP_PORT`, `APP_SMTP_USERNAME`, `APP_SMTP_PASSWORD`, `APP_SMTP_FROM`).
- `webpush` ignores `notify_url`: the destination is the browser subscriptions registered under Settings -> Notification channels -> Browser push, limited to users who may see the event (admins for instance notices, readers of the app for app events).

Both return a "not configured" error if the control plane has no master key set.

A `generic` webhook can send a bearer token: add `#auth=<token>` to the end of `notify_url` (percent-encode `#` and `%` in the token). The request carries `Authorization: Bearer <token>`, the fragment is never sent in the request, and the token is sealed with the rest of the URL.

### Quiet hours

A channel can hold non-critical alerts during a daily window (Settings -> Notification channels -> edit). Warning and info alerts that fire inside the window are recorded in alert history as `quiet_hours` and sent when the window ends if they are still firing; if they resolve first, nothing is sent. Critical alerts always notify. The window is evaluated in the time zone you choose, and an end earlier than the start spans midnight.

- CLI: `levelrail-cli channels quiet-hours <id> --start 22:00 --end 07:00 --timezone Europe/Berlin`, `--clear` to remove
- API: `GET`, `PUT`, `DELETE /api/v1/notification-channels/{id}/quiet-hours`

### Destination checks and visibility

<Warning>
`notify_url` often is the credential (a Slack webhook URL, a Telegram bot token, a PagerDuty routing key). A channel's credential (and its interactive approval signing secret) is envelope encrypted under the master key and decrypted only when a message is actually sent; `alerting.db` holds just a masked placeholder. See [Notification channel secrets](/security#notification-channel-secrets).
</Warning>

- **Save-time checks.** Creating or editing a channel whose `notify_url` is not an absolute `http` or `https` URL, or points at loopback, a private range, link-local or `localhost`, is refused with a `400` that names the cause. Every send goes through the same SSRF guard and would be rejected anyway.
- **Private networks.** A self-hosted target on a private network (a Mattermost, a Gotify, an internal webhook receiver) needs `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS=true` in the control plane's environment, set before the channel is created.
- **Hostnames** are checked by resolving them when you save. One that does not resolve yet is accepted, and the guard still applies on every send. `email`, `pagerduty`, `opsgenie`, `resend` and `webpush` hold an address or key rather than a URL, so they are not checked this way.
- **Who sees the destination.** A caller without `read:sensitive` (the `viewer` role, or a plain `read` token) gets `https://host/(hidden)` or `(hidden)` instead of the value when listing channels, an app's deploy notification targets, an app's alert rules and an app's log drain. `email` addresses stay visible. For an encrypted channel every caller, `operator` and `admin` included, sees only the placeholder. Saving a channel with the hidden placeholder keeps the stored value, and the test button sends through it. A deploy target or alert rule that carries its own `notify_url` instead of a `channel_id` is not encrypted, so attach a channel instead.

### Browser push (`webpush`)

Sends an OS-level notification to every registered browser using the Web Push protocol (RFC 8030/8291) with a VAPID keypair this control plane generates once and stores through `internal/secrets` (service `webpush`). Unlike every other kind, it works even when no dashboard tab is open or focused.

| Endpoint | Purpose |
| --- | --- |
| `GET /api/v1/settings/push-subscriptions/vapid-public-key` | The public half, which the dashboard passes to the browser's `PushManager.subscribe` |
| `POST /api/v1/settings/push-subscriptions` | Registers a subscription (endpoint plus the two subscribe-time keys) for the logged-in account |
| `GET`, `DELETE` on `/api/v1/settings/push-subscriptions` | List and revoke the caller's own registered browsers |

- All of these routes, and any `webpush`-kind send, return 501 ("not configured") when the control plane has no master key set.
- Dashboard: the browser push field of the channel dialog lists **Devices with push enabled**, each with its browser, the date it was added and **Remove**.
- CLI: `levelrail-cli push-subscriptions list` and `revoke <id>`. There is no `register` subcommand, since a subscription's endpoint and keys only ever come from a real browser's Push API.

### After a channel is repaired

When a channel that was marked as failing delivers again (a test-send counts), Levelrail sends it one summary: how many alerts did not reach it, which of them are still firing, the three newest names, and `levelrail-cli alerts inbox list` for the rest. It carries rule and app names only, and failed alerts are never replayed.

- Nothing is sent when no alert was missed. Deploy notifications are not part of the alert history, so they are not counted.
- A disabled channel, or one in quiet hours, gets the summary on its first delivery after that ends.
- A project channel is told only about alerts of that project's apps. PagerDuty and Opsgenie get a summary only while something is still firing. Browser push summaries go to admins.
- A routed alert held by quiet hours or the rate limit is listed in delivery history as `alert-held`. It does not count towards a failing channel.
- It is sent once and not retried. The attempt shows in `levelrail-cli alerts history`.
- Alerts that reached the channel only through [alert routing](#route-alerts-to-the-right-channel) are not recorded against it, so the summary then gives no total and may not name them.

### Retries, test-send and delivery history

Every kind, including `email`, retries up to 3 times on a transient failure with the same 500ms-then-1s backoff, through two send paths.

| Path | Retries on | Fails on first attempt |
| --- | --- | --- |
| HTTP kinds (`postJSONWithAuth`) | Transport errors (DNS, TLS, connection refused, timeout), 5xx or 429 | Any other status (malformed payload, bad credential, 404'd URL) |
| `email` (`sendEmailWithRetry`) | Transport failures (DNS, dial, TLS handshake, client timeout, any non-SMTP backend such as SES), SMTP 4xx replies | SMTP 5xx replies (bad recipient, bad auth, policy rejection) |

Retrying a request that is wrong to begin with only delays the real error.

Redirects are not followed: a 3xx answer counts as a failed delivery, so use the receiver's final URL. Each HTTP attempt times out after 20 seconds (`APP_NOTIFY_SEND_TIMEOUT`, a duration such as `30s`).

**Test-send** sends a test message through the channel's kind and URL:

- `POST /api/v1/notification-channels/test`: before saving (kind and `notify_url` in the body).
- `POST /api/v1/notification-channels/{id}/test`: against an existing channel.

Both run synchronously with a 10-second timeout. Only the existing-channel variant records a delivery-history row.

**Test all** on the Notification channels page tests the ticked channels one at a time, after one confirmation. Each is a real message, so switched-off channels and PagerDuty, Opsgenie and Pushover start unticked. Accepted means the other service took the message, not that a person saw it. Failed means the send did not work. Refused means the request itself was rejected. Unclear means the message may still have arrived. Keep the page open until the run ends.

**Delivery history.** `GET /api/v1/notification-channels/{id}/deliveries` lists every recorded send for a channel, newest first: test sends plus real deploy-outcome and alert-rule dispatches. Cursor pagination via `?before` (RFC3339 timestamp), default 50 rows, capped at 200.

**Retry a failed delivery.** Each failed row in the delivery history has a **Retry** button, also available as `POST /api/v1/notification-channels/{id}/deliveries/{delivery}/retry`. A retried test sends the test again. The original message of any other delivery is not stored, so the channel instead gets a short notice saying which kind of notification did not reach it, and to check the dashboard. Alerts held by quiet hours or the rate limit were never sent and cannot be retried. The same delivery can be retried once every 30 seconds (`alerts.delivery_retry_cooldown`); an earlier retry answers 429 with `Retry-After`.

From the CLI, list a channel's deliveries, then retry a failed one by its ID (needs the `write` ability):

```bash
levelrail-cli channels deliveries <channel>
levelrail-cli channels deliveries retry <channel> <delivery>
levelrail-cli channels deliveries retry <channel> --failed
```

<Note>
Deleting a channel still attached to a rule or deploy-notify target succeeds. The foreign key's `ON DELETE SET NULL` clears the reference instead of failing (unlike deleting a backup target).
</Note>

### Replace a channel before deleting it

**Delete** on a channel in the dashboard first lists the alert rules, deploy messages and [alert routes](#route-alerts-to-the-right-channel) that use it. Pick a replacement and choose **Move them and delete**, or **Delete anyway**.

- A test message goes through the replacement first. If it fails, nothing is moved.
- Rules keep every other setting, including their escalation timing. A rule that escalates to the old channel is moved too. A rule whose channel and escalation would both become the replacement is refused until you pick another escalation channel.
- Deploy messages get the new channel before the old one is removed. An app that already sends to the new channel gets no second entry.
- The old channel is deleted only when everything listed has moved. If an item is refused, gets no clear answer, or an app cannot be read, the channel is kept. Run it again to move what is left.
- Only an account with root access, with no organization or project selected, sees every app and route. Otherwise the channel is never called unused or deleted automatically. Root access is checked again just before that delete.
- An access policy that denies a root account also hides apps, and the dashboard cannot detect that, so check those apps yourself.
- The seeded admin email channel is where platform default alerts send. They are not listed or moved, so that channel is never deleted automatically.
- A channel limited to one project is refused for items outside that project.
- Platform default alerts, on-call schedules, forms, static sites, the update policy, database upgrade policies (`notify`), pipeline `notify` steps (`with.channel`) and digests can also use a channel. They are not listed or moved, so check them yourself.
- Deleting a channel also removes its quiet hours, message template, chat approvals and device sign-in notices. The replacement keeps its own settings.
- Keep the page open until it finishes.

The timeout of each request (`VITE_CHANNEL_REPLACE_TIMEOUT_MS`, default 30000) and how many run at once (`VITE_CHANNEL_REPLACE_CONCURRENCY`, default 4) are set when the dashboard is built.

## Secrets in alert output

Alert history error text and every notification delivery error pass through the same output masker as logs. A stored secret that a failing webhook or rejected request echoes back shows as `[redacted]` in `levelrail-cli alerts history` and in the channel's delivery history. Deploy notifications that quote log lines are masked the same way. Channel credentials are sealed separately, see [Notification channels](#notification-channels). The masking rules are in [Output masking](/environment-and-secrets#output-masking).

```bash
levelrail-cli alerts history --app my-app --limit 20
levelrail-cli channels deliveries <id> --limit 20
```

## Next steps

<CardGroup cols={2}>
  <Card title="Observability" href="/observability">
    Metrics, logs and the quick start.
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
