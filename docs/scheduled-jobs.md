---
title: "Scheduled jobs"
description: Run commands on a cron schedule against your app, in a fresh container with the app's env, secrets and volumes, with run history, logs, retries and alerts.
"og:url": "https://docs.levelrail.com/scheduled-jobs"
---

A job runs a command on a cron schedule for one app: a database migration, a
cache warm-up, a nightly report. Every run is recorded with its start, end,
exit code, duration, trigger and node, and its output is kept so you can read it
later from the dashboard or the CLI.

Jobs live on the app's **Jobs** tab, under `levelrail-cli jobs`, in
`app.yaml`, and at `/api/v1/apps/{name}/jobs`. They are the same jobs on every
surface.

## Where a job runs

| Mode | What happens |
| --- | --- |
| `fresh` (default) | A new container starts from the app's current image with the app's env vars, secrets, volumes and network, runs the command, and is removed. Like `docker run --rm` with the service's own spec. |
| `exec` | The command runs inside the app's running container. It fails with "container not running" when the app is down. |

A fresh job gets no published ports and no restart policy, and only the volumes
the app already declares. It runs as the image's user under the same Docker
guard rules as the app itself. On a [multi-node](/multi-node) setup the job runs on the node
the app is placed on.

The command is a real argv list with no shell involved. Use
`["sh", "-c", "..."]` for pipelines. The dashboard form wraps what you type in
`sh -c` for you. For a fresh job the command replaces the image's entrypoint, so
what you write is exactly what runs.

## Create a job

### Dashboard

Open the app, choose **Jobs**, then **Create job**. Pick the schedule
(daily, weekly or a cron expression), the time zone, and the policies below.
Use **Run now** on a row to try it immediately.

**Pause all** and **Turn on jobs** above the list change several jobs at once,
with a result per job. A run in progress continues. The list of jobs a pause
stopped is kept in that browser only; elsewhere you tick the jobs yourself.
The next deploy of an app with a `jobs:` list sets those jobs back to what
`app.yaml` says.

### CLI

```bash
levelrail-cli jobs create web nightly-migrate \
  --schedule "0 3 * * *" --timezone Europe/Berlin \
  --retries 2 --timeout 10m --concurrency forbid \
  -- sh -c "bin/migrate up"

levelrail-cli jobs list web
levelrail-cli jobs run web nightly-migrate
levelrail-cli jobs history web --status failed
levelrail-cli jobs logs web nightly-migrate
levelrail-cli jobs disable web nightly-migrate
```

Jobs belong to one service. If the name you pass is an app group (a multi-service app), the 404 lists the group's services; run the job on one of them, for example `jobs run my-app-web nightly-migrate`.

`<job>` is the job's name or its ID. `jobs logs` prints the latest run's output,
or a specific one with `--run RUN_ID`.

### Import a crontab

Moving from a plain server? Turn its crontab into jobs in one step:

```bash
crontab -l > crontab.txt
levelrail-cli jobs preview-crontab web --file crontab.txt --timezone Europe/Berlin  # the server's reading, writes nothing
levelrail-cli jobs import-crontab web --file crontab.txt --timezone Europe/Berlin --dry-run
levelrail-cli jobs import-crontab web --file crontab.txt --timezone Europe/Berlin
```

The command shows each job with its name, schedule, next run and command, and the
lines it cannot import with the reason, then asks before creating them.

- Jobs are created **disabled**, so they do not run twice while the old server
  still runs them. Turn off the old cron, then run the printed `jobs enable`
  commands, or pass `--enable`.
- Without `--timezone`, times are read in UTC.
- Each command runs as `sh -c "..."`, so the image needs `sh`. Paths marked
  "check this path" are absolute paths outside the app's volumes.
- `--system` reads the `/etc/crontab` format and drops the user column.
- Not imported: `@reboot`, lines with an unescaped `%`, `*/step` day fields
  combined with another day field, and lines after `CRON_TZ` without
  `--timezone`. Environment lines such as `PATH=` and `MAILTO=` are listed by
  name only.
- `--file -` reads stdin and needs `--yes` or `--dry-run`.
- Names come from the program and a hash of schedule and command, so running
  the import again skips jobs that exist. A changed line becomes a new job.
- If the app reaches its job limit, the import stops and lists what was created.

### app.yaml

```yaml
version: 1
services:
  web:
    build:
      type: dockerfile
      path: ./Dockerfile
    port: 3000
    jobs:
      - name: migrate
        schedule: "0 3 * * *"
        command: ["sh", "-c", "bin/migrate up"]
        timezone: Europe/Berlin
        concurrency: forbid
        timeout: 10m
        retries: 2
        retryBackoff: 30s
      - name: warm-cache
        schedule: "*/15 * * * *"
        command: ["bin/warm-cache"]
        memory: 256Mi
        cpu: 0.5
      - name: weekly-report
        schedule: "0 8 * * 1"
        command: ["bin/send-report", "--to", "team@example.com"]
        warnAfter: 30m
        catchUp: run-once
        catchUpLookback: 12h
```

Every deploy makes the service's `app.yaml` jobs match the list: new ones are
created, changed ones updated in place (keeping their history), and ones you
remove are deleted. A spec job is marked `app.yaml` in the dashboard and can only
be enabled or disabled there. Jobs you create in the dashboard or CLI are never
touched. A spec with no `jobs:` key leaves existing jobs alone; `jobs: []`
removes every spec job.

| Field | Default | Meaning |
| --- | --- | --- |
| `name` | required | Unique per app, lowercase letters, digits, `-`, `_`. |
| `schedule` | required | 5-field cron expression. |
| `command` | required | Argv list. |
| `timezone` | `UTC` | IANA zone the schedule is read in. |
| `mode` | `fresh` | `fresh` or `exec`. |
| `concurrency` | `forbid` | `allow`, `forbid` (skip while one is running) or `replace` (cancel the old run). |
| `timeout` | 10m | Per attempt. |
| `retries` | 0 | Extra attempts after a failure. |
| `retryBackoff` | 10s | First retry delay, doubled each retry, capped at 5m. |
| `catchUp` | `skip` | `skip` or `run-once` after downtime. |
| `catchUpLookback` | 1h | How far back `run-once` still applies. |
| `memory`, `cpu` | the app's | Limits for a fresh container. |
| `warnAfter` | none | Raises the running-too-long alert. |
| `enabled` | `true` | Set `false` to keep the job but not run it. |

Jobs created through the API default to `concurrency: allow`.

**Duplicate** on a job copies it, optionally into another app. The copy starts turned off.

In the dashboard, open the app's Scheduled tasks tab and choose **Import
crontab**. Paste the crontab, preview it, pick the jobs, then create them.
Nothing is created before you confirm. It follows the rules above and needs the
same access as creating a job.
With `/etc/crontab` input, the preview shows which user each line ran as; the
job runs as the image's user instead. The settings
`scheduled_tasks.import_max_bytes` and `scheduled_tasks.import_max_lines` bound
one preview.

Without access to sensitive values (`read_sensitive`), job lists and details
return an empty command marked `command_withheld`.

## Job chains

A job can run when another job of the same app succeeds, instead of on a schedule:

```bash
levelrail-cli jobs create web load --after extract -- node scripts/load.js
levelrail-cli jobs update web load --after ""   # back to its schedule
```

The API field is `after_job` (job ID or name). The follower starts once for each successful upstream run, after all of that run's retries, whether the upstream was scheduled or started by hand. A disabled follower does not start, and a failed upstream starts nothing. Chains across apps and cycles are rejected, and a job with followers cannot be deleted until they are unchained or deleted. Exec access is checked again when the follower starts. Each start is recorded, so a control plane restart never starts it twice; a restart in the instant between an upstream success and the follower start can skip that start. Jobs declared in app.yaml cannot be chained.

## When jobs run, and what survives a restart

The scheduler is level-triggered: each tick it works out which cron occurrence
is due from the job's saved high-water mark and the clock, claims that
occurrence in the database, and only then runs it. Because the claim is saved
before the command starts:

- A control plane restart never runs the same occurrence twice.
- A run that was in flight when the control plane stopped is marked
  **interrupted** and its container is removed. It is not retried, since the
  command may already have done real work.
- If the control plane was down across an occurrence, the job is either run once
  (`catchUp: run-once`, when the occurrence is inside the lookback window) or
  recorded as **missed** (`skip`). Nothing is dropped silently, and a job that
  was only just enabled does not backfill.

Time zones follow daylight saving: a wall time that does not exist on a spring
forward day runs once at the shifted time, and a repeated wall time on a fall
back day runs once.

## Spread work that starts together

On the **Schedules** page, backup and job rows you are allowed to run show **Run now**. It needs the same permission as editing that schedule and is recorded in the audit log. **View result** then opens the page with the run.

Presets tend to pick the same time, so backups, jobs, restarts and redeploys can all start in one minute. The **Schedules** page shows a "Crowded start times" card when that happens. **Spread them out** lists each schedule with its old and new time, and you choose which to move. **Undo** puts back the ones that still hold the new time.

```sh
levelrail-cli schedules pressure
levelrail-cli schedules spread --window 01:00-05:00
levelrail-cli schedules spread --yes
levelrail-cli schedules spread --undo schedule-spread-undo.json
```

- Only a fixed hour and minute is moved. Days and weekdays never change, and a move that would add or skip a run today is not offered.
- Jobs from `app.yaml`, chained jobs, stop and start hours and base backups stay. To keep any other schedule where it is, add its id to the `schedules.spread_fixed` setting.
- Work on one app or database keeps its order, so a backup taken before a restart stays before it.
- A time inside a maintenance window or deploy freeze is flagged and only applied when you pick it.
- Load is counted as the number of starts, not measured CPU or memory.

The window, the crowded count and the gap between times are the `schedules.spread_window`, `schedules.spread_crowded` and `schedules.spread_step_minutes` settings.

## Stopped apps

While an app is stopped, its runs are recorded as **Skipped, app stopped** (`skipped_stopped`). They do not count as failures and do not alert, and the schedule resumes when you start the app. A run you start by hand is skipped the same way, except for a fresh-container job, which runs in its own container. A sleeping app is not treated as stopped.

A task that stays disabled for more than 14 days shows up as a needs attention item (`schedules.disabled_task_days` runtime setting).

## History and logs

The job list shows each job's last run status and time, and how many runs in a row failed or were missed.

The Jobs tab shows the run history for the app, newest first, with a status
filter and a log view per run. The same data is at
`GET /api/v1/apps/{name}/job-runs` and `GET .../jobs/{job}/runs/{run}`. Each run
records the trigger (`schedule`, `manual` or `api`), attempts, exit code,
duration and node.

Output keeps the last 64 KiB of stdout and stderr. Values of the app's secrets
(and any env var whose name looks like a password, token, key or DSN) are
replaced with `[redacted]` before the output is stored.

Output of a fresh job is captured on the control plane's own node. On a remote
node the run still records its exit code and timing, but not output; use
`exec` mode when you need the output from a remote node.

### Run failed jobs again

After an outage, `levelrail-cli apps scheduled-tasks run-failed --since 24h`
lists the jobs, in apps you can see, whose last run failed, timed out, was
interrupted or missed, or found no container. After one confirmation each command
runs again in full, one at a time. Disabled, running and chained jobs are left
out. Preview with `--dry-run`, and add `--wait` for each result. A refusal for
one app skips only that app's jobs.

## Alerts
When you turn on alert on failure for a job and the app has no alert rule that sends job failures, the dashboard says so and offers **Create the alert** with a notification channel you pick.

Create alert rules on a job from **Alerts** or `levelrail-cli apps alerts create`
with `--scheduled-task-id <job id>`:

| Kind | Fires when |
| --- | --- |
| `scheduled_task_failure` | The job failed (after its retries) the given number of runs in a row. |
| `scheduled_task_missed` | Scheduled runs were missed (the control plane was down and catch-up did not cover them). |
| `scheduled_task_running_long` | A run has been going longer than the job's `warnAfter`. |

They use the same notification channels as every other alert.

## Heartbeat pings

A job can ping a monitor URL after every run. Set it when you create or update the job:

```bash
levelrail-cli jobs update web nightly-migrate --heartbeat-url https://hc-ping.com/YOUR-UUID
levelrail-cli jobs update web nightly-migrate --heartbeat-url https://hc-ping.com/YOUR-UUID --heartbeat-fail-url https://hc-ping.com/YOUR-UUID/fail
levelrail-cli jobs update web nightly-migrate --heartbeat-clear
```

`--heartbeat-url` is also accepted by `jobs create`. `--heartbeat-fail-url` needs `--heartbeat-url`.

- Success sends a GET to the ping URL.
- A failed or interrupted run sends a GET to the fail URL, which defaults to the ping URL plus `/fail`.
- Skipped runs and runs replaced by a newer one send nothing. A job of a stopped app sends nothing either, so pause its off-host heartbeat check if you stop the app for long.
- The URL is stored encrypted, needs the master key, and only its host is shown. It is included in control plane backups as ciphertext, so restoring needs the same master key.

Retry limits are runtime settings, listed in [Off-host heartbeat](/heartbeat#per-job-heartbeats).

## Limits and settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_JOBS_MAX_PER_APP` | 20 | Jobs per app. |
| `APP_JOBS_MAX_CONCURRENT_PER_APP` | 3 | Runs of one app in flight at once; more are skipped. |
| `APP_JOBS_DEFAULT_TIMEOUT` | 10m | Timeout for jobs that set none. |
| `APP_JOBS_MAX_RETRIES` | 5 | Upper bound on a job's retries. |
| `APP_JOBS_RETRY_BACKOFF` | 10s | Default first retry delay. |
| `APP_JOBS_RETRY_BACKOFF_MAX` | 5m | Cap on the doubling backoff. |
| `APP_JOBS_CATCH_UP_LOOKBACK` | 1h | Default catch-up window. |
| `APP_JOBS_HISTORY_KEEP` | 200 | Seeds the `scheduled_tasks.history_keep` runtime setting (runs kept per job). Change it live with `levelrail-cli settings runtime set scheduled_tasks.history_keep 50`. |
| `APP_JOBS_OUTPUT_RETENTION` | 720h | How long a run's output is kept. |
| `APP_JOBS_MAX_OUTPUT_BYTES` | 65536 | Output kept per run. |
| `APP_JOBS_ENV_MASK_MIN_LENGTH` | 8 | Shortest one-job `--env` value hidden in the output. Names that look secret, such as `API_TOKEN`, use half of it. |
| `APP_JOBS_BACKGROUND_TIMEOUT` | 15m | How long a background [http job](/scheduled-functions) is awaited. |
| `APP_SCHEDULED_TASK_SCHEDULER_INTERVAL` | 1m | How often the scheduler looks for due jobs. |

## Examples

Run migrations nightly and alert if they fail twice in a row:

```yaml
jobs:
  - name: migrate
    schedule: "0 3 * * *"
    command: ["sh", "-c", "bin/migrate up"]
    retries: 1
    concurrency: forbid
```

Warm a cache every 15 minutes with a small memory cap:

```bash
levelrail-cli jobs create web warm-cache --schedule "*/15 * * * *" \
  --memory 256 --cpu 0.5 -- bin/warm-cache
```

Email a report every Monday morning, and catch up if the server was rebooting:

```bash
levelrail-cli jobs create web weekly-report --schedule "0 8 * * 1" \
  --timezone America/New_York --catch-up run_once --catch-up-lookback 6h \
  --warn-after 30m -- sh -c 'bin/report | mail -s "Weekly report" team@example.com'
```

## Agents

With `--allow-write` in `--mode full` and a `root` token, the MCP server offers `add_scheduled_task` and `update_scheduled_task`, which also enables and disables a job. Each call asks for your confirmation. See [MCP write tools](/mcp#write-tools-allow-write).

## Related

- [app.yaml reference](/app-spec-reference)
- [Observability and alerts](/observability)
- [Scheduled deploys](/scheduled-deploys)

## HTTP jobs

A job can call a path on its own app instead of running a command. This is the
replacement for `vercel.json` crons. The control plane calls the app's internal
address, so there is no public round trip, and the app is woken first if it
sleeps.

```yaml
jobs:
  - name: cleanup
    schedule: "*/15 * * * *"
    http:
      path: /api/cron/cleanup
      method: GET          # GET (default) or POST
      headers:
        - name: Authorization
          secretRef: CRON_SECRET   # an app secret, read at run time
          prefix: "Bearer "
```

`path` must start with `/`. A header takes either a literal `value` or a
`secretRef`, never secret text in the file. The run history records the status
code, duration and a truncated response body. The request timeout comes from
the runtime setting `jobs.http_timeout_seconds` unless the job sets `timeout`.
The dashboard Jobs tab edits the same fields, headers included.

## Limits that fit

Levelrail reads each job's recorded runs and reports one finding per job: a
timeout that is too short, a job that never finishes, runs that overlap or take
longer than their interval, a memory kill reported by the runtime, a slowdown,
or a missing running-long warning.

In the dashboard open an app's Jobs tab and choose **Review** (or **All apps**).
Each row shows the old and new value before **Apply** or **Apply and run now**,
and **Undo** puts the old value back while the new one is still set. On the CLI:

```sh
levelrail-cli jobs health --app web
levelrail-cli jobs tune web/nightly-report
levelrail-cli jobs tune --all
```

A change applies from the next run; a running job is not stopped. `--run` starts
the job once after the change and is never implied, since a run can send mail or
charge money, and no run is started while one is in progress. A job edited since it was checked is skipped. Jobs declared in
`app.yaml` are changed there.

A value is only suggested after `job_health.min_runs` recorded runs. The other
thresholds are the `job_health.*` runtime settings. A memory limit is raised by
a step (no peak is stored) and never past `job_health.memory_server_percent` of
the server's memory. Jobs that share the app's memory limit are changed on the
app.
