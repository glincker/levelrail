---
title: "Workers and queues"
description: "See the job queues of an app linked to a managed Redis or Valkey: waiting, active and failed jobs, workers, and why a queue has stopped moving."
---

See the job queues of an app linked to a managed Redis, Valkey, KeyDB or Dragonfly database. The layout read today is BullMQ.

## Look at them

```
levelrail-cli apps queues web
levelrail-cli apps queues web emails --failed
levelrail-cli apps queues web --watch
```

Naming a queue that no linked database has exits with the not found code. When a database was only partly read or could not be read, the command says the queue cannot be ruled out and also exits non-zero.

`GET /api/v1/apps/{name}/queues` returns each queue with its counts. `GET /api/v1/apps/{name}/queues/{database}/{queue}/failed` lists the newest failed jobs.

## Retrying failed jobs

```
levelrail-cli apps queues retry web emails --job 42
levelrail-cli apps queues retry web emails --all --preview
```

Levelrail does not write queue keys itself. It runs the `bullmq` package installed in your app's image as a one-off job, so the retry follows your version of the library. It needs the same access as running a one-off command: `root` on the app and console exec enabled, plus read access to the database. `--all` retries at most `APP_QUEUES_RETRY_CAP` jobs (default 100). If the image has no `node` or cannot load `bullmq`, nothing changes and the command is shown. The result of a run on another server cannot be read.

## What it reads, and what it never reads

- Reading sends only read commands. Nothing is written to your database, and `KEYS` is not used. Queues are found with `SCAN` in a limited number of steps. When that is not enough the result says partial.
- A job's data, return value, options and stack trace are never read.
- A job's name and failure reason need `read:sensitive` and read access to the database. Counts need read access to the app and the database.
- Only database number 0 is read.

## Reading the numbers

An empty or `?` value means unknown, never zero. The oldest waiting age is unknown while prioritized jobs exist. Workers are counted from named client connections, so the count is unknown when the server shows no names. "No worker is active" is said only when nothing is active and the count is a proven zero. "Kept completed" is what the queue still holds, since most apps trim completed jobs.

## Limits

Read once per database and reused for a few seconds. These environment variables change the limits: `APP_QUEUES_SCAN_COUNT`, `APP_QUEUES_SCAN_STEPS`, `APP_QUEUES_SCAN_BUDGET_SECONDS`, `APP_QUEUES_MAX`, `APP_QUEUES_CACHE_SECONDS`, `APP_QUEUES_FAILED_LIMIT`, `APP_QUEUES_REASON_BYTES`. `APP_QUEUES_READ_TIMEOUT_SECONDS` (default: the scan budget) bounds each read made for an alert or autoscaling, and a timeout counts as unknown.

Retry, pause, clean and remove are not offered.

## Scale and alert on a queue

A queue is named `queue:DATABASE/QUEUE`, or `queue:DATABASE/PREFIX:QUEUE` for a prefix other than `bull`. The database must be a managed one the app links.

Autoscale on waiting plus active jobs per replica:

```
levelrail-cli apps autoscale set web --max 5 --metric queue:cache/emails --target 20
```

A paused or missing queue, or a read that fails, keeps the current replica count, and `apps autoscale show` says why.

Alerts:

```
levelrail-cli apps alerts create web --name "emails backlog" --kind queue_backlog --metric queue:cache/emails --threshold 100 --for-duration 5m
levelrail-cli apps alerts create web --name "emails failing" --kind queue_failures --metric queue:cache/emails --threshold 0 --for-duration 10m
```

`queue_backlog` fires when waiting jobs stay above the threshold for the duration. `queue_failures` fires when more than the threshold failed within the duration, counting new failures only (the threshold is at most `APP_QUEUES_ALERT_MAX_FAILURES`, default 1000). A queue that cannot be read neither fires nor resolves an alert. Notifications carry the queue name and counts, never job data.

A queue with waiting jobs and none active is reported as not processing only after the oldest one is older than `APP_QUEUES_STALLED_SECONDS` (default 60).
