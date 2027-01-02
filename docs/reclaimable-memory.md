---
title: "Reclaimable memory report (beta)"
description: A dry run that shows which idle apps could give memory back on this server, and at most how much.
"og:url": "https://docs.levelrail.com/reclaimable-memory"
---

The report answers one question: which idle apps on this server could give memory back, and at most how much. It is a dry run. Reading it never pauses, sleeps or reclaims anything. Applying a limit is a separate step, described under [Applying a limit](#applying-a-limit).

## Read it

Use `GET /api/v1/sleep/reclaimable` (needs read access, and lists only apps you can read) or `levelrail-cli nodes reclaimable`.

`expected_bytes` is an upper bound, limited by free swap. It is not a promise. The report shows eligible apps whatever the current [host pressure](/host-pressure) is, and `host_state` tells you what that is.

## Which apps appear

An app is a candidate only when all of these are known to be true: sleep when idle is on, a request can wake it, it is not a database, it has no open connections, deploy in progress, canary or awake dependents, it has been idle long enough, and it has a fresh memory sample. Anything unknown leaves it out, with the reason under `skipped`. Stopped apps and apps on other servers are not listed.

Right after the control plane starts, apps show `activity_unknown` until the sleep scheduler has watched them.

`blocked` is set when nothing can be listed: `host_unknown` (no host memory reading) or `no_swap`.

## Settings

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_SQUEEZE_IDLE` | 30m | How long an app must be idle. |
| `APP_SQUEEZE_MIN_BYTES` | 67108864 | Ignore apps using less than this. |
| `APP_SQUEEZE_MAX_SAMPLE_AGE` | 2m | Oldest memory or activity reading that counts. |
| `APP_SQUEEZE_WAKE_COOLDOWN` | 15m | Leave an app alone this long after it woke. |
| `APP_SQUEEZE_MARGIN_PERCENT` | 25 | Headroom added to the measured memory when a limit is applied (0 to 500). |
| `APP_SQUEEZE_LIMIT_MIN_DATA` | 24h | Memory history needed before a limit can be applied. |
| `APP_SQUEEZE_LIMIT_OOM_WINDOW` | 168h | An OOM kill this recent refuses an apply; an OOM this soon after one reverts it. |

## Applying a limit

Use the buttons on the Reclaimable memory card, `levelrail-cli apps reclaim-limit apply <app>` (with `--margin-percent N` to override the margin), or the API.

`POST /api/v1/apps/{name}/reclaim-limit` sets the app's memory limit to its reported memory plus the margin. The optional body `{"margin_percent": 40}` overrides the margin. It needs the same access as changing the app's resources. Only a person or a client acting for one starts an apply; the scheduler never applies a limit on its own.

The call is refused when the app is not a report candidate, runs several replicas, has too little history, was OOM killed recently, peaked above the new limit, or already has a limit at or below it.

`levelrail-cli apps reclaim-limit revert <app>` or `DELETE /api/v1/apps/{name}/reclaim-limit` restores the previous limit. If the app had no limit before, restoring it restarts the app, because Docker cannot remove a memory limit from a running one.

If the app is OOM killed within `APP_SQUEEZE_LIMIT_OOM_WINDOW` after an apply, Levelrail restores the previous limit automatically, records an app event, and writes an audit entry. A limit that was changed by hand since the apply is not reverted automatically.
