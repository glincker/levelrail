---
title: "Time travel"
description: "See what an app looked like at a past moment, what changed between two moments, and put its settings back."
---

See what an app looked like at a past moment, what changed between two moments, and put its settings back.

It composes what Levelrail already records: config revisions (env, secret references, scale, resources, domains, health) and deploy attempts (image, digest, commit). Nothing new is stored, so history reaches as far back as the config revision cap (`APP_CONFIG_REVISIONS_MAX`).

This page is about one app's settings. For the whole server, see [Time machine](/time-machine).

## State at a time

```
levelrail-cli apps at web --time 2026-12-01T10:30:00Z
levelrail-cli apps at web --time 36h
```

`GET /api/v1/apps/{name}/at?t=<RFC3339>` returns the config revision in force, the nearest successful deploy at or before `t`, env key names, secret reference names, domains, replicas, strategy, resources and health. Env and secret values are never returned. A time before the first recorded revision returns 404 with code `no_history_at_time`.

## Diff

```
levelrail-cli apps diff web --from 24h --to 1h
```

`GET /api/v1/apps/{name}/diff?from=&to=` (`to` defaults to now) returns typed changes: config fields as in `apps changes`, plus `deploy` entries for image, digest and commit.

## Guarded revert

```
levelrail-cli apps revert-to web --time 2h          # plan only
levelrail-cli apps revert-to web --time 2h --apply  # apply
levelrail-cli apps revert-to web --time 2h --apply --restart  # apply and restart now
```

`POST /api/v1/apps/{name}/at/revert?t=` resolves the revision in force at `t` and uses the same plan as `apps revert`. It is a dry run unless `dry_run=false`. It needs write access on the app and is audited. Only env, scale, resources, domains and health change; the image, databases and volumes are not touched, and secret values are not restored. Env changes apply on the next restart or deploy.
