---
title: "Platform receipt"
description: "A measured summary of what the platform did on its own over the last days."
---

The platform receipt counts what happened without you, from stored records only. Nothing is estimated and no money figures are shown.

## What it counts

| Figure | Source |
| --- | --- |
| Idle sleeps, time asleep, memory not held | Sleep history of apps and databases. Memory covers only sleeps that had a sample. |
| Wakes on demand and wake time | Wakes started by a request or a port connection. |
| Restarts after failed health checks or stopped containers | App events. |
| Automatic rollbacks | Successful rollback deploys. |
| Backups proven by restore | Passed restore drills and verified database restores. |
| Requests served on wake | Not recorded, so always "not measured". |

A figure reads "at least" when the records do not cover the whole window. Records removed by your retention settings are not counted.

You only see apps and databases you can read.

## Where to find it

- Dashboard: the "What the platform did" card on the home page.
- CLI: `levelrail-cli platform-receipt --days 7`
- API: `GET /api/v1/platform-receipt?days=7` (1 to 30 days, default 7).
