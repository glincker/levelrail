---
title: "Scheduled maintenance"
description: Announce planned downtime ahead of time with a dashboard banner, a status page entry and a channel notice, and optionally hold automatic deploys and quiet alerts for the window.
"og:url": "https://docs.levelrail.com/scheduled-maintenance"
---

A maintenance window is a one-off period you plan in advance. Users see it coming, the public status page lists it as scheduled maintenance, and your notification channels hear about it once, a lead time you choose before it starts.

This is different from [alert maintenance windows](/observability), which are recurring cron silences that mute alerts. A scheduled maintenance window announces and, if you ask, freezes deploys and [quiets alerts](#quiet-alerts-during-the-window). Domain maintenance mode always creates its own alert silence for down, DNS, certificate and request error or latency alerts only (CPU, memory, disk, restart and crash alerts still fire), see [maintenance mode](/domain-edge-controls#maintenance-mode).

## What a window does

| When | What happens |
| --- | --- |
| Up to 24 hours before the start (or your announce lead time if longer) | A banner appears at the top of the dashboard. It can be dismissed. |
| At the announce lead time | One notice goes to every enabled notification channel. |
| During the window | The banner turns into "maintenance in progress" and cannot be dismissed. With **all** scope, every status page component shows as under maintenance. |
| Any time | The window is listed on the public status page, in the scheduled and in-progress maintenance section, then for 14 days after it ends. |
| Between start and end, if freeze is on | Automatic deploys are held, exactly as for a [deploy freeze](/deploy-safety). Manual deploys need an override with a reason. |
| Between start and end, if alerts are quiet | A fixed list of alerts waits. Everything else still fires. |

The status page shows only the title and message. The scope target (an app or project name) is never published.

## Schedule one

<Tabs>
<Tab title="Dashboard">

Open **Settings, Scheduled maintenance** and choose **Schedule maintenance**. Times are entered in your browser time zone and stored in UTC.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli maintenance create \
  --title "Database storage upgrade" \
  --start 2026-11-01T02:00:00Z --duration 2h \
  --scope app --target web \
  --freeze --silence-alerts --notify-before 1h \
  --message "Writes are paused for about 10 minutes."

levelrail-cli maintenance start --for 1h --silence-alerts   # from now
levelrail-cli maintenance list
levelrail-cli maintenance delete mw_0123456789abcdef
```

</Tab>
</Tabs>

### Fields

| Field | Meaning |
| --- | --- |
| `title` | Up to 120 characters. Shown everywhere. |
| `message` | Optional details, up to 2000 bytes. |
| `scope` | `all`, `project` (target is a project id) or `app` (target is an app name). Scope decides which apps a freeze covers. |
| `starts_at`, `ends_at` | RFC 3339. A window lasts at most 30 days and must end in the future. |
| `freeze` | Hold automatic deploys for the window. |
| `silence_alerts` | Quiet alerts for the window. See below. |
| `announce_lead_minutes` | Minutes before the start to notify channels, 0 to 10080. 0 sends no notice. |

## Quiet alerts during the window

Turn on **Quiet alerts during the window**, or pass `--silence-alerts`. The list is fixed, so a window never hides everything.

| Alerts | Scope `app` or `project` | Scope `all` |
| --- | --- | --- |
| App unhealthy, domain, request errors and latency, crash loop | Quiet for the covered apps | Quiet |
| Certificate, database down, database crash loop, monitor | Still fire, they watch the whole server | Quiet |
| Backup, disk space, CPU and memory, server offline, audit chain, secrets, security advisories, failed jobs | Still fire | Still fire |

- Quiet alerts are still evaluated and appear in the alert history as silenced.
- An alert that is still true when the window ends notifies then, also if the control plane restarted in between.
- One alert can cover several apps, for example the built-in crash loop alert. It waits only for the covered apps, and still notifies about any other app.
- If the notice after the window cannot be sent, it is tried again until it gets out or the alert resolves.
- A project window follows its apps: one that joins or leaves the project is picked up within a minute.
- You need write access to the app, or to the project and all its apps. Quieting alerts with scope `all` needs root.
- To hear alerts again before the window ends, end its silence under **Alerts, Silences**. The window itself goes on.

## See the plan first

The dialog shows **During this window**: what goes quiet, what still fires, the apps covered, and the backups, jobs and other schedules that run inside it. The CLI shows the same and changes nothing:

```bash
levelrail-cli maintenance plan --scope app --target web \
  --start 2026-11-01T02:00:00Z --duration 2h
```

Maintenance never pauses a job or a backup. Where one command pauses a schedule, the plan prints it.

## Extend or end a window

Use **Extend** and **End now** in the list or on the banner, or:

```bash
levelrail-cli maintenance extend mw_0123456789abcdef --by 30m
levelrail-cli maintenance end mw_0123456789abcdef --notify
```

- Extending moves the deploy freeze and the quiet alerts to the new end too. The 30 day limit counts from the original start.
- Ending keeps the window in the status page history. A window that has not started is cancelled instead.
- `--notify` tells the enabled notification channels.
- A window that belongs to domain maintenance is changed on the domain, not here.

Cancelling a window in the dashboard asks first. A cancelled window cannot be restored.

## API

| Method and path | Ability | Purpose |
| --- | --- | --- |
| `GET /api/v1/scheduled-maintenance` | read | Windows from the last 7 days onward. `?current=true` returns only what the banner shows. |
| `POST /api/v1/scheduled-maintenance` | write:sensitive | Schedule a window. |
| `POST /api/v1/scheduled-maintenance/plan` | read | What a window would quiet, what still fires, the apps covered and what is scheduled inside it. Changes nothing. |
| `PATCH /api/v1/scheduled-maintenance/{id}` | write:sensitive, and write on the target | Change `title`, `message` or `ends_at`. `notify: true` sends a notice. |
| `POST /api/v1/scheduled-maintenance/{id}/end` | write:sensitive, and write on the target | End a running window now. `notify: true` sends a notice. |
| `DELETE /api/v1/scheduled-maintenance/{id}` | write:sensitive | Cancel a window. A freeze and quiet alerts end with it. |

Send an `Idempotency-Key` header when you create a window from a script, so a retry does not make a second one. The dashboard does, and so does the CLI in a CI job.

## Limits

- The banner is shown to everyone who can open the dashboard, labelled with its scope. It is not filtered per user.
- A cancelled window is removed, not kept in history.
- Putting a domain into [maintenance mode](/domain-edge-controls#maintenance-mode) with an end time creates a window for it. The domain stays in maintenance exactly as long as that window: when it ends, or you cancel it here, the domain's maintenance page goes away too.
- The lead-time notice is sent once. If no channel accepts it, it is retried every minute until the window ends.
- A domain in maintenance mode without an end time has no window. Use `--max-duration` or `APP_MAINTENANCE_MAX_DURATION` so it switches off on its own; see [maintenance mode](/domain-edge-controls#maintenance-mode).

## Windows created by domain maintenance

Domain maintenance mode links a window to itself so the status page and banner see it. With an end time the window is dated and ends maintenance. Without one the window is marked ongoing: the public status page shows it as in progress with no end, and it becomes completed the moment maintenance ends, whatever the cause. Ongoing windows have a placeholder end a year out that is never shown.
