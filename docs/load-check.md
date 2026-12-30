---
title: "Load check"
description: "Run a short, capped capacity check of one app through this server's own ingress and read the result as one sentence."
"og:url": "https://docs.levelrail.com/load-check"
---

A load check sends a small number of `GET /` requests to one of the app's own domains and says how the app answered. It is not a benchmark.

```
levelrail-cli apps load-check web
levelrail-cli apps load-check web --domain www.example.com
levelrail-cli apps load-check web --status
levelrail-cli apps load-check web --cancel
```

## What it can reach

Only a domain of the app whose `/` the ingress currently sends to that app (not a forwarder, another app's wildcard or the platform), and only through the ingress of the server that runs the control plane. No URL can be given, redirects are not followed and wildcard domains are skipped. An app without a domain cannot be checked. The HTTPS certificate must be trusted by the server, so a domain with a certificate from an internal CA reports failures.

It needs `write` on the app. A protected app, or one in a protected environment, also needs `--confirm`.

## Limits

| Setting | Env | Default | Range |
| --- | --- | --- | --- |
| `load_check.max_rate` | `APP_LOAD_CHECK_MAX_RATE` | 5 requests a second | 1 to 50 |
| `load_check.max_concurrency` | `APP_LOAD_CHECK_MAX_CONCURRENCY` | 2 at once | 1 to 10 |
| `load_check.duration_seconds` | `APP_LOAD_CHECK_DURATION_SECONDS` | 10 seconds | 1 to 60 |

One check runs at a time on the server. It never runs on a schedule. It stops early after 5 failures in a row, or when more than 1 in 5 requests fail after the first 10. A failure is no answer, a 5xx status or a 429. Other 4xx answers are counted apart. Redirects are counted apart too and are not a measurement of the app.

Each start and cancel is in the audit log. The latest result is kept in memory and is lost when the server restarts.

## API

`POST /api/v1/apps/{name}/load-check` with `{"domain": "...", "confirm": true}` (both optional) starts a run. `GET` on the same path returns it, and `POST .../load-check/cancel` stops it.
