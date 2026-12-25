---
title: "Canary deploys"
description: Send a share of an app's traffic to a new image or git commit in stages, promote it, or let the control plane roll it back when errors or latency rise.
"og:url": "https://docs.levelrail.com/canary-deploys"
---

Run a new image next to the current release and send it a percentage of
requests. If it looks healthy, promote it. If not, abort and every request
goes back to the release that was already serving. Nothing changes for the
stable release until you promote.

## How it works

- Starting a canary creates a hidden clone of the app (`<app>--canary`) with
  the same environment variables and secrets, running the new image. It does
  not appear in the apps list and has no domains of its own.
- Ingress splits each request between the app and the canary by weight (1 to
  99 percent). Without stickiness the split is per request, so one visitor can see
  both releases. The split follows a repeating cycle of 100 requests, so a
  weight of 20 sends exactly 20 of every 100 requests to the canary. A handful
  of requests may all land on one release.
- Visitors are sticky by default. The first response sets a cookie scoped to
  the app and the canary (`lr_canary_<app>_<id>`), and that visitor keeps the
  release they were given, so nobody flips between releases mid session. A
  weight change moves new visitors only. A new canary of the same app uses a
  new cookie. Turn it off with the `canary.sticky` setting to split every
  request by weight.
- A canary that is not running or not ready receives no traffic, so a bad
  image cannot take the app down. Weight 0 pauses the canary without removing it.
- **Promote** deploys the canary image to the app through the normal deploy
  path (readiness gate, rollback target, freeze and protection checks), then
  removes the clone.
- **Abort**, or deleting the app, removes the clone.

## Canary from git

For an app built from a git source, name a branch, tag or commit instead of an
image:

```
levelrail-cli apps canary start web --ref main --weight 10
levelrail-cli apps canary start web --ref main --stages 10,25,50,100
```

- The version is built first, with the same build settings, checks and
  pre-deploy snapshot as a deploy. Visitors stay on the current release while it builds.
- When the build succeeds the canary starts and gets its share. If it fails, or
  a freeze or protection starts meanwhile, no canary starts and the card and
  `status` say why. **Abort** stops a running build.
- If another version goes live while the canary runs, promoting is refused, so
  an older commit never replaces a newer deploy. Turn off deploy on push, or
  push after the canary ends, when `main` moves often.
- Promote deploys the exact image that took traffic, it is not built again.
- A restart of the control plane during the build ends it; start it again.

## One service of a repository that deploys several

When one push deploys several services, pick the service that takes the canary.
Only that service is built and shares its traffic, the others keep running their
current release.

```
levelrail-cli apps canary status shop-web
levelrail-cli apps canary start shop-web --service api --ref main --weight 10
levelrail-cli apps canary promote shop-web --service api
```

- `status` lists the services of the repository. `--service` takes the name used
  in the repository and works with every verb. You can also name the service's own
  app, such as `shop-api`, without `--service`.
- The service is built the way a push builds it: from its entry in the services
  list, or from the compose file that list points to, read at the version you name.
- The canary keeps the service's current variables, domains and limits. Other
  changes in the repository, such as a new variable or another service, arrive
  with the next normal deploy.
- Several services can each run a canary at the same time.
- Only requests that arrive through the service's address are shared. Calls from
  one service to another inside the private network go to the current release.
- A push that deploys the repository moves every service, so a canary that runs
  during it can no longer be promoted. Abort it and start again.
- You need deploy access to the service and to the app that holds the repository
  connection. Both must be in the same project and environment. The freeze,
  protection and approval checks of the service apply as for any canary.
- A service that runs a ready made image takes `--image` instead of `--ref`.

## Staged canaries with automatic rollback

Give the canary a stage schedule and the control plane runs it for you. It
sends the first share of traffic, watches the canary against the stable
release, and either moves to the next stage, promotes at the end, or rolls the
canary back.

```
levelrail-cli apps canary start web --image myorg/web:next --stages 10,25,50,100 --interval 5m
```

- Each stage observes the canary's own requests (5xx rate and p95 latency from
  the edge request stats) and the stable release's over the same window.
- The canary is rolled back, and the reason recorded, as soon as it has served
  at least `canary.min_requests` requests in the stage and its 5xx rate is
  more than `max_error_rate` above the stable release's, or its p95 latency is
  more than `max_p95_ratio` times the stable release's (and above
  `canary.p95_floor_ms`, so tiny latencies do not trip it).
- A stage advances once its interval has passed with enough canary traffic. A
  canary that gets no traffic waits; it is never promoted unobserved.
- A stage of 100 means promote: the image is deployed to the app through the
  normal deploy path and the canary is removed. **Promote now** skips the rest.
- Weight 0 pauses a staged canary. **Abort** removes it.
- The state lives in the database and a reconciler converges on it every
  `canary.tick`, so a control plane restart only reopens the current
  stage's observation window. A failed rollback or promote is retried.

### Defaults and per-app policy

Defaults are runtime settings, changed live in Settings (Deploys) or with
`levelrail-cli settings runtime set`. An `APP_CANARY_*` env variable only seeds a
setting that was never saved.

| Setting | Default | Meaning |
| --- | --- | --- |
| `canary.stages` | `10,25,50,100` | Stage schedule. |
| `canary.interval` | `5m` | Observation time per stage. |
| `canary.max_error_rate` | `0.02` | Allowed 5xx rate rise over the stable release. |
| `canary.max_p95_ratio` | `1.5` | Allowed p95 latency multiple. |
| `canary.min_requests` | `30` | Canary requests needed before a stage is judged. |
| `canary.p95_floor_ms` | `50` | Latency ratio is ignored below this p95. |
| `canary.tick` | `15s` | How often the reconciler runs. |
| `canary.max_health_failures` | `1` | Rolls back once the canary's liveness probe has failed this many times in a row. 0 turns it off. |
| `canary.alert_rule_id` | empty | Rolls back while this alert rule is firing. Empty turns it off. |

An app overrides them in `app.yaml`. A deploy saves the block, and `canary
start` without `--weight` then runs staged with it:

```yaml
services:
  web:
    image: myorg/web:1
    strategy: canary
    canary:
      stages: [10, 25, 50, 100]
      interval: 10m
      max_error_rate: 0.01
      max_p95_ratio: 1.3
```

`strategy: canary` only saves this policy. The stable app still deploys
blue-green, and a canary starts when you start one (CLI, dashboard, API or MCP).

## Limits

- One canary per app or service.
- A single replica and no pinned host port. Stopped apps and apps under a deploy
  freeze are refused. An app built from source needs a git ref, not an image.
- An app deployed as a whole from a compose file in git cannot build a canary of
  one of its services from git.
- The canary has its own container and its own data connections. If the app
  writes to a database, the canary writes to it too.

## CLI

```
levelrail-cli apps canary start web --image myorg/web:next --weight 10
levelrail-cli apps canary start web --ref feature/checkout --weight 10
levelrail-cli apps canary weight web --weight 50
levelrail-cli apps canary status web
levelrail-cli apps canary promote web
levelrail-cli apps canary abort web
```

`status` on a staged canary prints the stage, the canary and stable request
counts, error rates and p95, and what happens next. With the canary gone it
prints how the last one ended. All verbs take `--json`.

## Dashboard

App, Deploys: the Canary release card has the start form. An app built from git
shows a branch, tag or commit field, any other app an image field. Fill in stages for
a staged canary, or a traffic share for a manual one. A running staged canary
shows a stage progress bar, the live error rate and p95 of the canary next to
the stable release, and **Promote now** and **Abort** buttons. After a rollback
the card says why.

For a repository that deploys several services the card first shows its services.
Pick the one that takes the canary. A service that cannot take one says why.

## API

`GET`, `POST`, `PUT` and `DELETE /api/v1/apps/{name}/canary`, and
`POST /api/v1/apps/{name}/canary/promote`. All need the `deploy` ability, and
`GET` needs `read`. `POST` takes `image` or `ref`,
`stages`, `interval`, `max_error_rate` and
`max_p95_ratio` for a staged canary. With `ref` it answers 202 and `GET`
shows `build` until the canary runs. `GET` returns the stage, the live
comparison and the last outcome. For a repository that deploys several services
it also returns `services`, each with the app `name` to start its canary on. See the [API reference](/api-reference).

## MCP

`get_canary` reads the same status. `start_canary`, `promote_canary` and
`abort_canary` change state and are registered in `full` mode only.

## Verified

Run on a real control plane with Docker and embedded Caddy: weights of 30 and
20 produced exactly 30 and 20 canary responses per 100 requests, weight 0
sent everything to the stable release, and promote left only the new image
serving. A weight change reaches ingress within seconds. A new canary takes up
to about 30 seconds to start its container.

## Pluggable judging

Each tick the canary reconciler asks the active rollout judge for a verdict: hold, advance, promote or rollback, with a reason that shows in `apps canary status` and the rollout view. The judge sees the canary and stable samples, the stage schedule, your thresholds and the health and alert signals. The built-in judge applies the rules described above. A pluggable decider can replace it; if the decider errors or returns an unknown verdict, the stage is held and nothing is promoted.

## Troubleshooting

### Cannot start a canary on this app

**Likely cause:** The app is built from source and an image was given, it has multiple replicas, a pinned host port, is stopped, or is under a deploy freeze.

**How to confirm:** Run `levelrail-cli apps canary start <name> --image <image>`. The error will state which limitation applies.

**Fix:** If the app is built from source, use `--ref <branch>` instead of `--image`. If it has multiple replicas, scale it to one. If it has a pinned host port, remove it first.

### Canary is not receiving traffic

**Likely cause:** The canary container is not running or failed its readiness check, or the weight is set to 0.

**How to confirm:** Run `levelrail-cli apps canary status <name>` and check the canary app's container status in the dashboard (it is named `<app>--canary` but not listed in the apps view).

**Fix:** Check the canary app's logs with `levelrail-cli apps logs <app>--canary -f` for startup errors. If the image is bad, abort the canary and start a new one with a different image. If the weight is 0, increase it with `levelrail-cli apps canary weight <name> --weight 10`.

### Promote gets stuck or times out

**Likely cause:** The canary image does not pass the readiness gate (same as a normal deploy), or there is a deploy freeze blocking it.

**How to confirm:** Run `levelrail-cli apps deploys show <name>` and check the failure details. Look for a deploy freeze in Settings > Deploy safety.

**Fix:** Check the canary image logs and fix any startup issues. If there is a deploy freeze, promote after the freeze window ends, or override it with a reason.

### Still stuck

For help with a stuck canary deploy, check [Deploy failures](deploy-failures.md) for the failure code, or run `levelrail-cli apps diagnose <name>` and share its output.
