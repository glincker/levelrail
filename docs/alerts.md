---
title: "Alerts"
sidebarTitle: "Alerts"
description: Alert rules, the inbox, history, silences, maintenance windows and the 20 notification channel kinds, with the dashboard, CLI and API steps for each.
"og:url": "https://docs.levelrail.com/alerts"
---

An alert is a rule the control plane evaluates, plus a notification channel it sends to when the rule fires. Everything runs inside the control plane, so no outside service is needed to evaluate rules. This page covers what each kind watches, how to create rules and channels, and how to control the noise.

## Prerequisites

- An account with write access to the app you want to alert on (platform-wide rules need the platform access your role allows).
- At least one notification channel (see [Notification channels](#how-do-i-get-notified-in-slack) below).
- The `levelrail-cli` tool, if you create rules from the terminal (see [CLI reference](/cli-reference)).

## What can trigger an alert?

A rule has a kind, and the kind decides what it watches. The kinds in `internal/alerting`:

- Apps: `threshold` (a metric, a comparator and a value, held for a duration), `crashloop`, `oom_killed`, `slo_burn`, `log_pattern`, `log_level_rate`, `deploy_failed`.
- Jobs: `scheduled_task_failure`, `scheduled_task_missed`, `scheduled_task_running_long`, `job_failing`. See [Scheduled jobs](/scheduled-jobs).
- Certificates and domains: `cert_expiry`, `cert_expiring`, `cert_renewal_stalled`, `parked_domain_cert_expiry`, `domain_health`, `domain_not_resolving`, `domain_registration_expiry`, `domain_traffic_drop`.
- Nodes and resource pressure: `node_offline`, `node_disk_space`, `node_host_guardrail`, `node_resource_usage`, `node_cpu`, `node_memory`, `node_cert_expiring`, `volume_usage`, `patch_status`, `version_skew`. See [Host pressure](/host-pressure).
- Job queues: `queue_backlog`, `queue_failures` (see [Queues](/queues)).
- Databases: `database_down`, `database_connections_high`, `database_disk_high`, `database_backup_failing`, `database_backup_stale`, `pooler_saturated`, `database_crash_loop`, `database_disk_growth`, `database_connections_saturated`, `database_backup_missing`, `database_cache_hit_low`, `database_long_queries`.
- Backups and exports: `backup_failed`, `backup_missing`, `backup_copy_behind`, `control_plane_backup_stale`, `restore_drill_failed`, `log_archive_stale`, `export_behind`.
- Apps: `app_unhealthy` reports a container failing its liveness probe past the failure threshold and resolves when the probe passes; scope it to one app with a `service:<app>` resource. `vuln_new_critical` fires while a running release has critical findings its deploy-time scan did not have (needs `supply_chain.rescan_hours`, see [supply chain](/supply-chain)); `advisory_match` reports running images matching a feed advisory and stays quiet until you turn on the `alerts.advisory_notify` setting; `alerts.advisory_min_severity` (default `high`) sets the floor.
- Platform: `registry_refresh_failing`, `dns_credential_failing`, `email_delivery_failing`, `cleanup_failing`, `mesh_link_down` (the private link between two servers stays down for `alerts.mesh_link_hold`, default 5m; never fires with the mesh off), `ups_on_battery` (the UPS reports battery power; see the `ups.*` settings), `budget_threshold`, `secret_ref_failing` (an app env reference to an external secret store does not resolve, names the reference never the value), `cert_write_failing` (a certificate could not be saved to storage, for example on a full disk, names the domain and failure class, clears when a later write succeeds), `audit_chain_broken` (the scheduled audit log verification found an edited, removed or truncated row, set the interval with `audit.verify_interval_minutes`, 0 turns it off).

The seeded `volume_usage` rule covers app volumes on every node. Set per-volume budgets with `volumes.size_budgets` (`app/volume=10GiB`, comma separated), and read current usage on the Storage page, with `levelrail-cli apps volumes usage [app]` (add `--json`) or `GET /api/v1/storage/volume-usage`.
- Uptime: `monitor_down`, which reports a down [monitor](/monitors), and `monitor_unknown`, which reports one that cannot be judged. Monitors are experimental and off unless `APP_MONITORS_ENABLED` is true.

## How do I create a rule?

Rules can be created from the dashboard, the CLI or the API. They all store the same rule.

<Tabs>
<Tab title="Dashboard">

<Steps>
<Step title="Open the app's Alerts section">

Choose **Create alert rule**.

</Step>
<Step title="Pick a kind and fill its fields">

Each kind asks only for the fields it needs. Platform-wide kinds (for example `node_offline` or `control_plane_backup_stale`) are not tied to one app, and their resource is only a display label.

</Step>
<Step title="Attach a channel and save">

Attach a notification channel and save the rule.

<Tip>
Optional settings are a severity (`info`, `warning` or `critical`), labels that silences can match, a consecutive failure count, and a flap threshold and window. Left empty, the control plane defaults apply.
</Tip>

</Step>
</Steps>

</Tab>
<Tab title="CLI">

Rules belong to an app and live under `apps alerts`:

```bash
levelrail-cli apps alerts create web --name "High CPU" --kind threshold --metric cpu_percent --comparator ">" --threshold 90 --for-duration 5m --channel-id CHANNEL_ID --severity warning
levelrail-cli apps alerts create web --name "Restart loop" --kind crashloop --restart-count-threshold 3 --restart-window 5m --channel-id CHANNEL_ID
levelrail-cli apps alerts list web
levelrail-cli apps alerts update web RULE_ID --threshold 95
levelrail-cli apps alerts delete web RULE_ID
levelrail-cli apps alerts template web --profile-type web --channel CHANNEL_ID
```

`threshold` needs `--metric`, `--comparator` and `--threshold`. `crashloop` needs `--restart-count-threshold` and `--restart-window`. Run `levelrail-cli apps alerts create -h` for the other flags.

</Tab>
<Tab title="API">

Calls with `write` ability change rules and calls with `read` ability list them:

| Method and path | Purpose |
| --- | --- |
| `GET`, `POST /api/v1/apps/{name}/alerts` | List or create rules |
| `PUT`, `DELETE /api/v1/apps/{name}/alerts/{id}` | Update or delete a rule |
| `POST /api/v1/apps/{name}/alerts/{id}/silence` | Silence one rule |
| `POST /api/v1/apps/{name}/alerts/apply-template` | Apply an alert template |
| `GET /api/v1/alert-templates` | List alert templates |

A rule body carries `name`, `kind`, `channel_id`, `enabled`, `severity`, `labels` and the kind fields such as `metric`, `comparator`, `threshold` and `for_duration`. See the [API reference](/api-reference).

</Tab>
</Tabs>

<Note>
The dashboard rule dialog, the CLI and the API do not accept exactly the same list of kinds. The API accepts every kind above. The CLI `apps alerts create` accepts the kinds named in its `--kind` help (see [CLI reference](/cli-reference)).
</Note>

## Which alerts exist by default?

A set of platform-wide rules is seeded on first boot, and you can turn each on or off. They include certificate expiry at 14, 7, 3 and 1 days (`APP_DEFAULT_ALERT_CERT_DAYS` changes the days), node offline, node disk space, control plane backup stale, restore drill failed, backup copy behind, export destination failing, log archive failing, registry credential refresh failing, outbound email failing, data cleanup failing, a failed deploy, a failed database backup, a stale database backup, a database down, an app crash looping (3 restarts in 10 minutes) and an app returning many 5xx errors (5 percent or more over the request window). Existing installs get the two new rules once on upgrade; a rule you deleted or edited is never re-added or overwritten. A `monitor_down` default is added when `APP_MONITORS_ENABLED` is true.

In the dashboard they are in **Alerts, Defaults**, with a switch per alert and a reset. From the CLI:

```bash
levelrail-cli alerts defaults show
levelrail-cli alerts defaults disable            # master switch for all default alerts
levelrail-cli alerts defaults enable
levelrail-cli alerts defaults list
levelrail-cli alerts defaults disable ID
levelrail-cli alerts defaults enable ID
levelrail-cli alerts defaults reset
```

API: `GET /api/v1/alert-defaults`, `PUT /api/v1/alert-defaults/{id}`, `POST /api/v1/alert-defaults/reset`, `GET` and `PUT /api/v1/alert-defaults/settings`.

Default alerts always reach the in-app inbox, and the admin email only when email is set up. The master switch is the `alerts.defaults_enabled` runtime setting, and the crash loop and 5xx thresholds are `alerts.default_crashloop_restarts`, `alerts.default_5xx_percent` and `alerts.default_5xx_min_requests`.

## Which database health alerts are on by default?

Four rules watch every managed database from metrics Levelrail already collects. They are seeded on and send through your existing channels. Each message names the database, the value and the next step, and links to the metrics page (`/databases/{name}/metrics`) or to `/databases/{name}/settings?section=backups`.

| Rule | Fires when | Settings (all live) |
| --- | --- | --- |
| `database_crash_loop` | The container keeps restarting while it starts. Critical. | `alerts.database.crash_loop_enabled` |
| `database_disk_growth` | The 7 day growth trend fills the data volume within the warning days (warning) or the critical days (critical). | `alerts.database.disk_growth_enabled`, `disk_growth_warn_days`, `disk_growth_critical_days`, `disk_growth_for` |
| `database_connections_saturated` | Connections in use stay over the percent of max connections. | `alerts.database.connections_enabled`, `connections_percent`, `connections_for` |
| `database_cache_hit_low` | Postgres served less than the set percent of block requests from cache over the recent window (15 minutes or three sample intervals). Windows with too few blocks are not judged. | `alerts.database.cache_hit_enabled`, `cache_hit_percent`, `cache_hit_for`, `cache_hit_min_blocks` |
| `database_long_queries` | Postgres has at least the set number of statements running longer than `databases.stats_long_query_seconds`. | `alerts.database.long_queries_enabled`, `long_queries_count`, `long_queries_for` |
| `database_backup_missing` | A database with a backup schedule has no successful backup inside the window, or a database with real data has no backup storage at all. | `alerts.database.backup_missing_enabled`, `backup_missing_window`, `backup_unprotected_mb` |

A rule stays firing until the value is clearly back inside its limit, so a reading on the line does not flap. A database with no fresh statistics never starts one of these alerts, and a firing connections, cache or long query alert stays open while a recently sampled database (within 24 hours) has gone silent. Databases on remote nodes and non-Postgres engines are not sampled for these figures. Only counts are stored, never query text. Read the latest figures with `levelrail-cli databases health <name>` or `GET /api/v1/databases/{name}/health-figures`. Read copy lag has its own platform-wide rule kind, `replica_lag` (see [Alert rules](/alert-rules-and-channels#platform-wide-rules-and-thresholds)). The Doctor page shows one `database_alerts` row listing every database breaching a rule right now.

## Pull request previews

The default rules and the weekly digest leave out pull request previews and their throwaway databases, so a broken branch does not alert the team. A rule you make for one preview still fires, and branch deploys are alerted like any app. If the preview lookup fails, previews are alerted on as before. The weekly digest still counts previews in cost. To include them everywhere, turn on the `alerts.include_previews` runtime setting.

## Weekly digest

One plain text mail a week with apps, deploys, restarts, certificates, backups and disk use. It is off by default. Turn it on with the `alerts.digest_schedule` runtime setting (for example `mon@08`, UTC) or `levelrail-cli alerts digest schedule mon@08`. It is sent to the admin only when email is configured. See it first with `levelrail-cli alerts digest preview`.

The summary also counts server warnings opened and cleared, and names the ones still open.

It also says what the platform did that week, such as idle sleeps, wakes, automatic rollbacks and backups proven by restore. For up to five apps with a failed deploy or a restart, it lists the last three changes since the app was last healthy.

## How do server warnings reach me?

Status page warnings (disk health, threats, expiring tokens and more) are sent without an alert rule. See [Warnings that reach you](/attention-center#warnings-that-reach-you).

## Where do I see what fired?

The Alerts page has seven tabs: Inbox, History, Routing, Silences, Maintenance, Defaults and Tuning.

- Inbox: alerts that reached you, with per-account read state, routing and an optional daily digest. See [Alert inbox](/alert-inbox).
- History: every firing and resolution, and what happened to each notification. Outcomes are `sent`, `silenced`, `grouped`, `inhibited`, `failed`, `ratelimited`, `flapping` and `skipped`. History is kept for 30 days by default (runtime setting `retention.alert_history_days`, seeded by `APP_ALERT_HISTORY_RETENTION`).

```bash
levelrail-cli alerts history --app web --outcome failed --limit 20
levelrail-cli alerts history --changes
```

`--changes` adds what changed on the app before each firing. API: `GET /api/v1/alert-history` and `GET /api/v1/apps/{name}/alert-history`.

Alert history can be searched by rule, app or server and exported with **Export CSV**. The search covers loaded entries, so load older ones to search further back. The alert defaults panel has **Preview the weekly digest**, which sends nothing.

## Will I hear about it?

**Alerts > Coverage** shows every app and database against the ways it can fail: down, crash loop, failed deploy, failed backup and a filling disk. Each cell is one of:

| State | Meaning |
| --- | --- |
| Covered | A rule watches it and the alert reaches a channel. |
| Silent | A rule watches it, but the alert reaches no channel. |
| Off | No rule watches it. |
| Not applicable | The resource has no volume or no backup schedule, or this failure does not apply to it. |

Pick a channel and select **Enable** on a gap. For an app this creates a rule for that app, and needs the same permission as creating a rule. Database alerts are built in and shared, so enabling one switches on that default alert, adds an alert route to the channel and covers every database. Only a root account can do that.

Silences and maintenance windows are not counted. Preview environments are left out unless default alerts include them. You only see the apps and databases you can read.

The same grid is available from the command line with `levelrail-cli alerts coverage` and from `GET /api/v1/alert-coverage`.

## How reliable have my apps been?

**Alerts > Reliability** reports the last 30 days (7 and 90 are also available) for each app: uptime, deploy success, crash restarts, alerts fired and restore proofs, with charts per day. Use **Print** to keep a copy or save it as a PDF.

- Uptime comes from status page probes, so it is empty for apps that are not on the status page. Degraded probes count as up.
- Deploy success counts finished deploys only. Running and cancelled deploys are left out.
- Only a limited restart history is kept for each app. A marked restart count is a lower bound.
- An alert sent to several channels counts once.
- Days are UTC. Preview environments are left out, and you only see the apps you can read.

The same numbers are available from `levelrail-cli alerts reliability --days 30` and from `GET /api/v1/reliability-report`.

## How do I route alerts to the right people?

A route sends matching alerts to one extra notification channel. The rule's own destination (a channel, a URL or browser push) is still used, so a route never takes an alert away from anyone.

```bash
levelrail-cli alerts routes create --name "web critical" --app web --severity critical --channel CHANNEL_ID
levelrail-cli alerts routes create --name "everything else" --default --channel CHANNEL_ID
levelrail-cli alerts routes preview --app web --severity critical
```

- In the dashboard, open Alerts, then the Routing tab, to list, order, edit and preview routes. A rule whose own channel is disabled stays silent, so routes do not apply to it.
- Routes can match an app, a project, a team, a severity and a rule kind. Every matcher you set must match.
- Routes are checked by `position` (lowest first), then by age. The first match wins unless it has `--continue`.
- The default route takes no matchers. It applies only when an alert would otherwise reach no channel, including when the matched channel is disabled or deleted.
- A channel that belongs to a project only receives alerts about apps in that project. Node, domain and platform alerts only go to channels without a project, and only match routes without an app, project or team.
- An app route also records the app's team. If an app with the same name is later created in another team, the route does not match it.
- If the app's project and team cannot be looked up, no route is applied to that alert; the rule's own destination still receives it.
- Routes apply to alert rules. Deploy notifications keep their own targets. Escalations go only to the escalation channel.
- Silences and maintenance windows apply before routing. A routed channel in quiet hours does not receive a non critical alert later: the skipped delivery is recorded on the channel. Routed channel failures, quiet hours and rate limits are recorded on that channel only and never mark the rule's own notification as failed or hold back its resolved notice. A rule with no destination of its own reports a failure when every routed send fails, so it can be retried.

Managing routes needs write access to every app the route covers. A project or team route also needs write access to that project or team itself, even when it holds no apps. A route without an app, project or team (including the default route) needs root, or instance wide write with no IAM policy attached. Project and team routes are listed only to callers who can read that project or team. `preview` sends nothing and needs read access to the app you name.

## How do I tune a noisy alert rule?

Open Alerts, then the Tuning tab. It checks your rules against what happened over the last 7 days and lists the ones that need attention, one finding per rule.

| Finding | What it means | What you can do |
| --- | --- | --- |
| Target is gone | The app or server no longer exists | Remove the rule |
| Always muted | Every firing was muted | End the mute, or remove the rule |
| No data | The metric stopped sending data | Look at the cause |
| Tells nobody | No channel and no route | Set a channel. If it also fires too often, a limit is suggested too |
| Flapping | It keeps switching between firing and resolved | Use the suggested limit |
| Noisy | It fired more often than your noise limit | Use the suggested limit |

```bash
levelrail-cli alerts tune
levelrail-cli alerts tune --app web --days 14
levelrail-cli alerts tune --apply --dry-run
levelrail-cli alerts tune --apply
levelrail-cli alerts backtest web RULE_ID --threshold 90 --for 5m
```

- A suggestion is tested on stored readings first. You see the old and new limit with the firings for each, and a chart. Nothing changes until you confirm.
- A suggestion first tries a longer wait, then a higher limit. It is offered only when the long firings in the past, and those that ended because the readings stopped, would still have fired.
- Suggestions exist for CPU and memory rules. Other findings point you to the cause.
- There is no suggestion when the app crashed or ran out of memory in the period, or when only hourly averages are left of it.
- If a rule was changed after you looked, it is skipped and reported. The others still apply.
- A limit change can be undone: use Undo in the tab, or the command the CLI prints. Removing a rule asks for its name and cannot be undone.
- `alerts backtest` and the edit dialog of a threshold rule say how often a limit would have fired. Older readings are averages, so the answer then says "at least". When there are no readings it says the rule cannot be tested.

The noise limits are runtime settings that start with `alerts.tuning_`. API: `GET /api/v1/alert-history/tuning`, `POST /api/v1/alert-history/tuning/apply` and `GET /api/v1/apps/{name}/alerts/{id}/backtest`.

## How do I mute an alert?

A silence stops matching alerts from notifying while they keep evaluating and stay in history. Every filter you give must match.

```bash
levelrail-cli alerts silence web RULE_ID --for 4h --reason "planned migration"
levelrail-cli alerts silences create --dry-run --node node-1 --severity warning
levelrail-cli alerts silences create --for 2h --node node-1 --severity warning
levelrail-cli alerts silences list
levelrail-cli alerts silences delete ID
```

Filters are rule, app, node, kind, severity, metric and label. API: `GET`, `POST /api/v1/alert-silences` and `DELETE /api/v1/alert-silences/{id}`. `GET /api/v1/alert-silences/preview` says how many rules a silence would cover and whether you may create it, without saving anything. `alerts silences create --dry-run` shows the same from the CLI. The count does not look at labels.

## Who can mute what?

You can mute what you can change. The same rule covers creating, editing and ending a mute, in the dashboard, the CLI, the API and for agents.

| What the mute covers | What you need |
| --- | --- |
| Named apps, or rules of those apps | Write access to every one of them |
| Nodes, rule kinds, severities, labels or metrics without naming an app | Root |
| Rules that watch the whole server, such as certificate expiry, a server offline or a failed deploy, also when they are filed under an app | Root |
| A maintenance window for everything or for nodes | Root |
| Default alert settings and resetting them | Root |

- The silence dialog shows how many rules a silence covers and says when it needs root.
- A mute for an app covers the alerts about that app, and a mute for a node covers the alerts of the apps on it. Neither covers rules that watch the whole server.
- Deleting an app for good takes its name out of every mute, and ends a mute that named only that app. While the delete can be undone the mutes stay.
- A mute that reaches further than named apps or rules is marked Broad, with who made it.
- Maintenance started by someone allowed to do so quiets its own alerts as before.
- If you can only see some apps, mutes that cover others are left out of the list. The `X-Hidden-Count` response header says how many.
- Agent tokens mute named apps only, within the environments they are allowed to change.

## How do I mute alerts during planned work?

Create a maintenance window: a recurring silence defined by a cron expression, a duration and a time zone, scoped to all apps and nodes, to apps or to nodes.

```bash
levelrail-cli alerts maintenance create --name "Weekly patching" --cron "0 3 * * 0" --duration 2h --tz Europe/Berlin --scope node --target node-1
levelrail-cli alerts maintenance list
levelrail-cli alerts maintenance update ID --disabled
levelrail-cli alerts maintenance delete ID
```

API: `/api/v1/alert-maintenance-windows`. For one-off planned downtime shown on the dashboard and the public status page, use [Scheduled maintenance](/scheduled-maintenance) instead.

## How do I get notified in Slack?

Connect a Slack channel once, then attach it to rules. The same steps work for every kind.

<Steps>
<Step title="Connect the channel">

Open **Settings, Notification channels** and choose **Connect channel**.

</Step>
<Step title="Paste the destination">

Pick the kind, name it and paste the destination (for Slack, an incoming webhook URL).

</Step>
<Step title="Send a test and attach it">

Send a test, then attach the channel to a rule.

</Step>
</Steps>

The same from the CLI:

```bash
levelrail-cli channels create --name team-slack --kind slack --notify-url https://hooks.slack.com/services/XXX
levelrail-cli channels test CHANNEL_ID
levelrail-cli channels deliveries CHANNEL_ID
levelrail-cli channels quiet-hours CHANNEL_ID --start 22:00 --end 07:00 --timezone Europe/Berlin
```

`test` sends a real message and `deliveries` lists the recorded send history. Quiet hours hold back non-critical firing notifications on one channel. A disabled channel also silences the rules attached to it. API: `/api/v1/notification-channels`, with `/test`, `/deliveries` and `/quiet-hours`.

<Warning>
An incoming webhook URL lets anyone who has it post to that Slack channel, so treat it as a secret. The examples use a placeholder, not a real URL.
</Warning>

A channel can be limited to one project by setting `project_id` when you create or update it through the API (blank means instance wide). A project channel only serves alert rules and deploy targets of apps filed under that project; attaching it to another project's app is refused with `unknown channel_id`.

## How do I send deploy messages of many apps to one channel?

`channels attach` adds a connected channel as a deploy notification target on many apps at once:

```bash
levelrail-cli channels attach team-slack --all --dry-run
levelrail-cli channels attach team-slack --all
levelrail-cli channels attach CHANNEL_ID --project PROJECT_ID --yes
levelrail-cli channels attach team-slack --app web --app worker
```

It prints the plan, asks for confirmation (`--yes` skips the question), sends one test message and only then changes apps, one at a time. If the test message fails, nothing changes.

- Only apps you can see are covered. `--all` and `--project` leave preview apps out and say how many.
- An app that already sends to the channel is left alone, including a target that is switched off. Targets for other channels are kept.
- A channel limited to one project is added only to apps of that project.
- Each app ends as `added`, `already_there`, `switched_off`, `other_project`, `refused`, `unclear`, `not_checked` or `not_tried`. Running the same command again is safe.
- Apps created later are not covered: run the command again.
- This covers deploy messages only. For alert rules use `apps alerts template --channel`.

## Which notification channels are supported?

The code defines 20 kinds. Maturity is from [Feature status](/feature-status).

| Kind | Label in the dashboard | Maturity |
| --- | --- | --- |
| `generic` | Generic webhook | stable |
| `email` | Email | stable |
| `slack` | Slack | beta |
| `discord` | Discord | beta |
| `telegram` | Telegram | beta |
| `pushover` | Pushover | beta |
| `pagerduty` | PagerDuty | beta |
| `teams` | Microsoft Teams | beta |
| `resend` | Resend | beta |
| `ntfy` | ntfy | beta |
| `gotify` | Gotify | beta |
| `mattermost` | Mattermost | beta |
| `lark` | Lark | beta |
| `rocketchat` | Rocket.Chat | beta |
| `opsgenie` | Opsgenie | beta |
| `webex` | Webex | beta |
| `googlechat` | Google Chat | beta |
| `matrix` | Matrix | beta |
| `zulip` | Zulip | beta |
| `webpush` | Browser push | beta |

Beta means tested against local fakes that check each vendor's documented payload shape, with no real vendor account accepting a send yet. `webpush` is tested with a recording sender only, and its destination is the registered browser subscriptions instead of a URL. Only users who may see an event receive it: instance notices go to admins, and app events go to users who can read that app. `channels create` accepts every kind except `webpush`. For email providers see [Email notifications](/email-notifications).

## How does Levelrail avoid alert noise?

Several controls sit between a firing rule and the channel:

- Consecutive failures: a rule fires only after its condition holds for this many evaluations in a row. Default 1 (`APP_ALERT_CONSECUTIVE_FAILURES`), or set per rule.
- Flap detection: a rule that fires 5 times in 30 minutes is marked flapping (`APP_ALERT_FLAP_THRESHOLD`, `APP_ALERT_FLAP_WINDOW`, or per rule).
- Grouping: firing alerts for one target can be buffered into one summary. Off by default (`APP_ALERT_GROUP_WINDOW` is 0). A repeat of the same rule replaces its entry in the group.
- Rate limit: at most 30 sends per 10 minutes per target (`APP_ALERT_CHANNEL_RATE_LIMIT`, `APP_ALERT_CHANNEL_RATE_WINDOW`). Over the limit, the send is recorded as `ratelimited`.
- Inhibition: alerts for apps on a node that is offline are recorded as `inhibited`, so the node alert is the one you see.
- Sleeping apps: an app stopped by [sleep when idle](/sleep-when-idle) sends no alerts while it sleeps. A firing alert is recorded as `inhibited` ("app is asleep by design") and is sent if it is still firing after the app wakes. Turn on the runtime setting `alerts.notify_on_sleep` (Settings, Runtime settings, Observability card, or `levelrail-cli settings runtime set alerts.notify_on_sleep true`) to be told about sleeping apps too. Default off, applied live.
- Silences, maintenance windows and channel quiet hours, above.

Severity is `info`, `warning` or `critical`. The inbox hides `info` by default.

<Warning>
Noise control state is held in memory, so a control plane restart forgets pending groups and streaks.
</Warning>

## How do alerts relate to the status page and heartbeats?

They are separate. Alerts notify you. The [status page](/status-page) is what your users see, and only monitors with the status link setting open and resolve its incidents. The [off-host heartbeat](/heartbeat) is a ping an outside service watches, so you hear about a dead control plane that cannot send alerts itself. [External monitoring](/external-monitoring) compares the three.

Deploy results can also go to a channel with `levelrail-cli apps deploy-notify-targets create <app> --channel-id ID`, and signed JSON events go out through [Event webhooks](/event-webhooks).

## Next steps

- [Alert inbox](/alert-inbox): read, route and digest the alerts that reached you.
- [Observability](/observability): the metrics and logs rules evaluate.
- [Email notifications](/email-notifications): set up the email provider behind the email channel.
- [Monitors](/monitors): uptime checks that feed the `monitor_down` rule.
- [Scheduled jobs](/scheduled-jobs): the job rules for failed, missed or long-running runs.
- [CLI reference](/cli-reference): every `apps alerts`, `alerts` and `channels` command.
