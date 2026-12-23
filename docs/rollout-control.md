---
title: "Rollout control"
description: "Tune rolling deploys with max_surge and max_unavailable, and protect running replicas with a min_available disruption budget."
"og:url": "https://docs.levelrail.com/rollout-control"
---

With `strategy: rolling` and more than one replica, Levelrail replaces
replicas in waves. Two settings decide how big a wave is, and a third
protects your app from operations that would take too many replicas down
at once.

```yaml
services:
  web:
    replicas: 6
    strategy: rolling
    rollout:
      max_surge: 2          # up to 2 extra replicas while a wave starts
      max_unavailable: 25%  # up to 1 of 6 replicas may be down during the rollout
      min_available: 4      # voluntary operations must leave 4 replicas up
      progress_deadline: 10m  # stop a rollout still running after 10 minutes
      min_ready: 30s          # a new wave stays ready 30 seconds before the next starts
      drain_delay: 20s        # a replaced replica keeps serving 20 seconds before it stops
```

Each value is a whole number or a percent of `replicas`. Percents round up
for `max_surge` and `min_available`, and down for `max_unavailable`, so
rounding never makes a rollout less safe.

## How a wave runs

A wave replaces `max_surge + max_unavailable` replicas:

1. Up to `max_unavailable` old replicas stop first.
2. The wave's new replicas start one after another, and each has to pass
   its readiness check.
3. The rest of the wave's old replicas stop.

Healthy replicas never drop below `replicas - max_unavailable`. Extra
containers stay within `max_surge`, except while a drain window or a held
previous release keeps old replicas running on purpose (see
[Deploy safety](/deploy-safety)).

If a new replica fails readiness or crash loops, the rollout stops at that
wave. The usual crash loop rollback then applies, the same as for a single
replica deploy.

## Drain delay

`drain_delay` is a Go duration such as `20s`. A replaced replica keeps running for at least that long after traffic moves to its successor, so requests already in flight finish before the container stops. It only lengthens the deploy drain window (`drain_timeout`), never shortens it, and it is empty (no extra delay) by default.

## Progress deadline and min ready time

`progress_deadline` and `min_ready` are Go durations such as `10m` or `30s`, and `min_ready` must be shorter than `progress_deadline`. They are saved with the rest of the block and by `PUT /api/v1/apps/{name}/rollout`. A rollout still starting waves after `progress_deadline` (time spent paused does not count) fails with the `ProgressDeadlineExceeded` reason: it starts no further replicas of that release, the previous release keeps serving, and later passes keep that status until a new image or a redeploy starts a fresh rollout with its own clock. It does not roll back on its own. After each wave but the last, the rollout waits `min_ready` (the reconciler requeues rather than blocking) and checks the new replicas are still running before the next wave starts and the old replicas retire. Both are off by default.

## Pause and resume

A rolling deploy can be held between waves so you can inspect the new
replicas before the rest start:

```bash
levelrail-cli rollout pause web
levelrail-cli rollout resume web
levelrail-cli rollout abort web
```

A pause takes effect at the next wave boundary, so a wave that already
started finishes first. While paused, `rollout waves` and the dashboard
show the rollout as paused at that wave, and a restart of the control
plane keeps the pause. `rollout abort` rolls the app back to its previous
deploy, the same as `apps rollback`, and the hold lapses because the
release changed. The dashboard shows Pause and Resume on the rollout panel
of a deploy. The API is `POST /api/v1/apps/{name}/rollout/pause` and
`/resume`, both needing the deploy ability.

## Canary step plan

A staged canary can hold each weight for its own time, or until you move it:

```yaml
canary:
  steps:
    - { weight: 10, pause: 5m }
    - { weight: 50, pause: manual }
    - { weight: 100 }
```

A step without `pause` uses `canary.interval`. The canary is judged the
whole time it holds, a manual pause included: a breach of the error rate,
latency, health or alert gate rolls it back to the previous release. A
`manual` step waits until you run `levelrail-cli apps canary promote web
--step`, which moves to the next step (the last step promotes). The API is
`POST /api/v1/apps/{name}/canary/promote?step=true`. From the CLI the plan
is `apps canary start web --image <ref> --steps 10:5m,50:manual,100`.
`apps canary status` shows the current step and whether it waits for you.

## Defaults

Unset values come from runtime settings, which you change live in Settings
(Deploys), with `levelrail-cli settings runtime set`, or through the API. The next
rollout uses the new value.

| Setting | Meaning | Seeded from |
| --- | --- | --- |
| `rollout.max_surge` | default `max_surge` | `APP_ROLLOUT_MAX_SURGE` |
| `rollout.max_unavailable` | default `max_unavailable` | `APP_ROLLOUT_MAX_UNAVAILABLE` |
| `rollout.min_available` | default `min_available` | `APP_ROLLOUT_MIN_AVAILABLE` |
| `rollout.progress_deadline` | default `progress_deadline`, empty is off | `APP_ROLLOUT_PROGRESS_DEADLINE` |
| `rollout.min_ready` | default `min_ready`, empty is off | `APP_ROLLOUT_MIN_READY` |
| `rollout.drain_delay` | default `drain_delay`, empty adds no delay | `APP_ROLLOUT_DRAIN_DELAY` |

The env variable only seeds a setting that was never saved. With nothing
set, a rollout replaces one replica at a time and keeps every replica
serving, which is how rolling deploys worked before these settings
existed. An invalid value is ignored and that default is used instead.

## Disruption budget

`min_available` blocks voluntary operations that would leave fewer
replicas up than it allows:

- `apps stop` (all replicas stop)
- `apps restart` with `strategy: rolling` when `max_unavailable` would
  breach the budget (blue-green and canary restarts prove the new set
  first, so they are never blocked)
- node drain, for every running app on that node
- scheduled restarts (the run is skipped and retried, never forced)
- autoscale scale down: the app is trimmed to its `min_available` floor,
  or held when no replica can go (reason `DisruptionBudget`). The runtime
  setting `rollout.budget_extra` (default on) switches this guard off.
- rolling deploys, which never drop below the floor between waves

Janitor pruning only removes stopped containers no desired app owns, so
it cannot lower the number of serving replicas and needs no check.

A blocked call returns HTTP 409, and the message says what to do: scale
the app up first, wait for its replicas to be ready, or lower
`rollout.min_available` in app.yaml. To go ahead anyway, call the API
with `?force=true`.

Restarting or stopping a whole project (`apps projects restart`,
`apps projects stop`) or several apps at once (`apps bulk restart`,
`apps bulk stop`) skips any app over its budget and says why. `--force` overrides the budget. A
protected app is always skipped, so remove its protection first.

A project stop also keeps up any database used by an app it left running, through an
attachment, a connection variable or a value that names it. When that cannot be ruled
out for such an app (for example it reads external secrets), the database stays up.

## Changing the policy of a running app

```bash
lrail rollout set web --progress-deadline 10m --min-ready 30s --drain-delay 5s
lrail rollout set web --min-available ""   # back to the server default
```

Flags you leave out keep their saved value. The same six fields are in the
dashboard's rolling update budget card.

## Watching a rollout

```bash
lrail rollout waves web          # policy, wave N of M, replica counts
lrail rollout waves web --json   # the same, as JSON
lrail rollout status web         # the counts, then wait for convergence
```

The API is `GET /api/v1/apps/{name}/rollout`. It returns the saved policy,
what that policy resolves to for the current replica count, and the last
recorded progress: wave, waves, updated, ready, unavailable and surge.
Progress is kept in memory, so it is empty again after the control plane
restarts. In the dashboard, the Rollout tab of a deploy shows the same
counts while a rolling deploy runs.

## The held previous release

After a cutover the previous release keeps running for the hold window so a
rollback is instant. Docker cannot relabel a running container, so the new
release's containers carry `platform-reserved.supersedes=<container base name>`
naming the release they replaced; `docker ps --filter
label=platform-reserved.supersedes` shows which older container is that held
release and not a stray duplicate. The app page shows a "Previous release
held, removed in ..." chip until the hold ends (`previous_release_held_until`
in `GET /api/v1/apps/{name}`).

Deleting an app also deletes its saved rollout progress row.
