---
title: "What changed since it last worked"
description: "A plain timeline of what was recorded as changing since the app last worked."
"og:url": "https://docs.levelrail.com/since-healthy"
---

The app overview has a card that lists what was recorded as changing since the
app last worked, oldest first. It is a plain timeline: it does not guess a cause
or change anything.

- API: `GET /api/v1/apps/{name}/since-healthy`
- CLI: `levelrail-cli apps since-healthy <app-name> [--json]`

No healthy time is recorded yet, so the list starts at the last successful
deploy and says so. Without one, all recorded changes are shown. At most 200
entries are returned.

Entries carry names only (env and secret key names, domain names, database
names and versions), never values.

## What you see

| Source | Needs |
| --- | --- |
| Deploys, app events, env key changes, restarts | read on the app |
| Linked database version upgrades | read on that database |
| Linked database schema changes and latest password rotation | read:sensitive on that database |
| Domain settings changes (from the audit log) | root |

A note names each source that is not recorded, does not reach back to the start,
or is hidden by your permissions. Only the most recent password rotation of a
database is recorded.
