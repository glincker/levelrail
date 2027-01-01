---
title: "Deploy safety"
description: "What stands between a deploy trigger and serving: readiness gate, drain, pinned rollback targets, post-deploy watch with auto rollback, and freeze windows."
"og:image": "https://docs.levelrail.com/public/og/deploy-safety.png"
"twitter:image": "https://docs.levelrail.com/public/og/deploy-safety.png"
"og:url": "https://docs.levelrail.com/deploy-safety"
---

Use this page to understand what protects a deploy between the trigger and live traffic, and how to tune or override each check.

Between "a deploy was triggered" and "that exact content is serving",
Levelrail runs a series of checks. A release has to pass a readiness gate
and hold it for a stable window. The previous release drains. Rollback
targets are pinned, and a post-deploy watch rolls a bad release back. On
top of that there are digest checks, a stale-deploy guard, freeze windows,
and a short hold of the previous release after cutover. The diagram shows
the order.

```mermaid
flowchart TD
  T["Deploy triggered<br/>(push, release, pipeline, freeze release)"] --> S{"Stale-deploy guard<br/>(sequence number + commit order)"}
  S -->|superseded or stale commit| Drop["Marked superseded, no-op"]
  S -->|ok| W{"Freeze window active?"}
  W -->|yes, no override| Held["Held (frozen),<br/>replayed once the window ends"]
  W -->|no, or override with reason| B["Build, start new container(s)"]
  B --> R{"Readiness probe"}
  R -->|fail| Keep1["Previous release keeps serving"]
  R -->|pass| G{"Stable window<br/>(N passes in a row, no restart or OOM kill)"}
  G -->|exit, OOM or restart| Keep3["Gate failed<br/>previous release keeps serving"]
  G -->|pass| D{"Digest-truthful check<br/>(running image ID vs pinned digest)"}
  D -->|mismatch| Keep2["Ready: False, ImageDigestMismatch<br/>previous release keeps serving"]
  D -->|match| Cutover["Cut traffic to the new release<br/>(blue-green / rolling), pin it as a rollback target"]
  Cutover --> Hold["Previous release drains, then stays held<br/>(instant rollback window)"]
  Hold --> Watch{"Post-deploy watch<br/>(crashloop, OOM kill, 5xx share)"}
  Watch -->|trips| RB["Automatic rollback to the last good release<br/>with its config, through the same gate"]
  Watch -->|quiet for the window| Cleared["Cleared"]
```

## Readiness gate

A new container takes traffic only when all of these hold:

- its readiness probe passed `APP_DEPLOY_SUCCESS_THRESHOLD` times in a row
  (default `2`; a failed probe resets the streak),
- it has been running for `APP_DEPLOY_STABLE_WINDOW` (default `10s`),
- it did not exit, restart or get OOM-killed inside that window. The
  controller compares Docker's `RestartCount`, `StartedAt`, `OOMKilled` and
  exit code against what it saw when the window began.

An app with no readiness probe but a declared port is gated on a TCP
connect to that port, with the same consecutive passes and stable window as
any probe. A connection that is accepted and then dropped (what Docker's
published-port proxy does when nothing listens behind it) counts as a
failure, so an image that never listens fails the deploy and the previous
release keeps serving. An app with neither a port nor a probe has nothing to
check: readiness is only "the container is running". The gate timeline says
so in a note, and the deploy suggestions recommend adding a health check.

An app with no readiness probe still has to survive the stable window. A
container that fails the gate is stopped and the deploy attempt is marked
failed with a reason (`OOMKilledDuringStableWindow`,
`ExitedDuringStableWindow`, `RestartedDuringStableWindow`,
`StabilityGateTimeout`, or the existing `ReadinessFailed`,
`OOMKilledDuringReadiness`, `ExitedDuringReadiness`). The previous release
never stops serving: ingress keeps routing to it because the new release
never reports ready. The next reconcile retries the new release under the
crash restart backoff.

Any exit counts, code 0 included: a service container that stops is not
serving, whatever its exit code says. A container that exits while its
readiness probe is still being waited on is noticed within a second, not at
the probe's own interval. The condition, the deploy history and the gate
timeline then say exactly what happened, for example
`Container exited with code 0 after 2s, before it became ready`, and the
last 200 lines the container printed are captured with the failed deploy and
shown on the deploy page, the app overview and the logs page. With the
stable window set to `0` for an app that also has nothing to probe, the
release must still keep running for `APP_DEPLOY_STARTUP_WATCH` (default `3s`,
`0` disables it). Scheduled tasks and job runs are one-shot containers and
are not gated: for them exit 0 is success.

Multi-replica releases are gated replica by replica. With blue-green,
nothing from the old release is retired until every new replica passed its
own gate, so a release where replica 0 passes and replica 1 is OOM-killed
leaves the old release fully in place.

## Drain

After cutover the previous release keeps running for at least
`APP_DEPLOY_DRAIN_TIMEOUT` (default `15s`), measured from the cutover
itself, so requests already in flight on it finish before it is stopped.
Ingress moves new requests to the new release in the same reconcile pass.
With a drain configured, rolling deploys also stop retiring old replicas
mid-pass: they all drain together after the pass, because ingress keeps
balancing over them until then. The drain timeout is a floor on the hold
described in [Holding the previous release](#holding-the-previous-release).

## Rollback pins

Every release that takes traffic is pinned: its image gets an extra local
tag (`<short-name>-rollback/<app>:<deploy-id>`) and a row in the store. A
tagged image is never dangling, so image cleanup can never remove a
rollback target, even after a rebuild moved the original tag to new
content. The newest `APP_DEPLOY_ROLLBACK_PINS` (default `3`) per app are
kept; older pins are untagged without force, so Docker still refuses to
remove an image a container uses.

Rolling back to a deploy (dashboard **Roll back to this**,
`apps deploys rollback-to`, `POST .../deploys/{id}/rollback`) deploys its
registry digest when it has one, otherwise its pin. It restores that
deploy's config too: literal env values, port, health checks, replicas,
strategy, resources and labels. Secret, database and vault references keep
their current values, and domains, volumes and host ports stay as they are
now. `?config=false` keeps the current config. The rollback is an ordinary
deploy, so it passes the same readiness gate.

## Post-deploy watch

For `APP_DEPLOY_WATCH_WINDOW` (default `5m`) after cutover the release is
watched every `APP_DEPLOY_WATCH_INTERVAL` (default `10s`). The watch trips
when:

| Trigger | Default | Reason |
| --- | --- | --- |
| A container was OOM-killed | always | `PostDeployOOMKilled` |
| Restarts (or an exit) reach the limit | `APP_DEPLOY_WATCH_MAX_RESTARTS=2` | `PostDeployCrashloop`, `PostDeployExited` |
| Share of 5xx answers through the ingress | `APP_DEPLOY_WATCH_ERROR_RATE=0.2` after `APP_DEPLOY_WATCH_MIN_REQUESTS=20` requests | `PostDeployErrorRate` |

The 5xx share comes from the ingress request metrics the app already has.
The first metrics sample after cutover is left out, since it can still hold
answers from the previous release.

A p95 latency regression is a soft signal: the new release's p95 must reach
`APP_DEPLOY_WATCH_LATENCY_RATIO` (default `2`) times the previous release's
p95 over the window before cutover, rise by at least
`APP_DEPLOY_WATCH_LATENCY_MIN_DELTA` (default `100ms`), have
`APP_DEPLOY_WATCH_MIN_REQUESTS` requests on both sides, and hold for
`APP_DEPLOY_WATCH_SOFT_TICKS` (default `3`) checks in a row, so one slow
request never counts. A soft signal only sends an alert (reason
`PostDeployLatencyRegression`) unless the app opted in to soft rollback
(`APP_DEPLOY_WATCH_SOFT_ROLLBACK`, or per app) and its mode is `auto`.
A ratio of `0` turns the check off.

The watch has a mode, set by `APP_DEPLOY_WATCH_MODE` (default `auto`) or
per app: `off` does not watch, `notify` alerts on a trip, `auto` also rolls
back. `APP_DEPLOY_AUTO_ROLLBACK=true` is still read and means `auto`.

While a watch is open, the deploy detail page shows its progress with
**Stop watching** and **Roll back now** buttons. The same are
`levelrail-cli apps watch stop web` and `apps rollback`, and
`POST /api/v1/apps/{name}/watch/stop`.

When a hard signal trips the watch, the deploy attempt is marked failed with the reason,
an alert goes out through the app's deploy notification channels, and in
`auto` mode the app is rolled back to the
newest pinned release that is still marked succeeded, with that release's
config. A release the watch already tripped on is failed, so rollbacks never
ping-pong, and a release that is itself an automatic rollback is never
rolled back again: that points at something outside the app, so it is left
for an operator. With auto-rollback on, the previous release is held for the
whole watch window, so the rollback target is still running if the watch
trips.

## Config change verdict

After you save env, scale, resources, domains or health settings, Levelrail says whether that change broke the app. It reads the restart history, request counts and 5xx counts on both sides of the change, with the post-deploy watch settings. It never reverts anything.

```sh
levelrail-cli apps change-guard my-app
```

The same verdict shows above the recent changes list (`GET /api/v1/apps/{name}/change-guard`). It covers the latest recorded change only.

| Verdict | Meaning |
| --- | --- |
| `ok` | The watch window passed with no failure signal. |
| `suspect` | Crashes, OOM kills or a 5xx rise appeared after the change and were not there before. |
| `cannot_tell` | Not enough to decide. |

You get `cannot_tell` when no container newer than the change exists yet, when there are no samples on one side, when traffic is too low, when the app was already failing, when a deploy ran in the same period, or while the window is still open. Smoke check results are not used here. On a remote server the change counts as applied only once the new container passes readiness. Env values are masked in the response.

## Smoke checks

A readiness probe asks one path before a release takes traffic. Smoke checks
ask a list of paths after it did, for example the login page and one API call.
They are off until you turn them on, and each app has its own list.

```bash
levelrail-cli apps smoke set web --check /health=200 --check /login --on-failure rollback
levelrail-cli apps smoke run web        # ask the running app now
levelrail-cli apps smoke result web     # what the newest deploy found
levelrail-cli apps smoke off web        # stop checking, keep the paths
```

In the dashboard, open a deploy and use **Smoke checks** under **Roll out**.

After the cutover every path is requested from the app's own container, once per
`APP_DEPLOY_WATCH_INTERVAL`. The first round in which every path answers with
its expected status passes the deploy. A check fails the deploy only after
`APP_DEPLOY_SMOKE_ATTEMPTS` failed rounds in a row. Then:

| On failure | What happens |
| --- | --- |
| `notify` (default) | The app's deploy notification channels get an alert. The release keeps serving |
| `rollback` | The deploy is marked failed with reason `PostDeploySmokeFailed` and the previous release comes back, with the same rules as the post-deploy watch: never away from a release an operator rolled back to, and never twice in a row |

`rollback` applies even when the watch mode is `off` or `notify`, because you
chose it for these checks.

- A path starts with `/` and belongs to this app. Full URLs are refused and
  redirects are not followed, so a check never leaves the app.
- The status is a code, a list or a range, such as `200`, `200,204` or
  `200-399` (the default).
- Requests go to the first container with its address as the host name. An app
  that only answers its own domain may return `400`; allow the address or
  expect that status.
- An app that cannot be asked (its server is offline, the container was
  replaced, no port) is recorded as `skipped`. That is never a rollback. With
  `rollback` you get an alert, because the release was not checked.
- Changes apply from the next deploy. Turning checks on does not judge the
  release that is already live. Changing them, turning them off or stopping the
  post-deploy watch ends the checks of the current release.
- `apps smoke run` never rolls back. It exits `7` unless every path passed.
- Everyone who can read the app can read the paths, so keep tokens out of them.

| Env | Default | What it sets |
| --- | --- | --- |
| `APP_DEPLOY_SMOKE_ATTEMPTS` | `3` | failed rounds in a row before a check counts, per app up to `20` |
| `APP_DEPLOY_SMOKE_TIMEOUT` | `5s` | how long one path may take, from `100ms` to `30s` |
| `APP_DEPLOY_SMOKE_MAX_CHECKS` | `10` | paths one app may list |
| `APP_DEPLOY_SMOKE_PARALLEL` | `8` | apps asked at the same time |

The API is `GET` and `PUT /api/v1/apps/{name}/smoke-checks`,
`POST /api/v1/apps/{name}/smoke-checks/run` and
`GET /api/v1/apps/{name}/deploys/{deployId}/smoke`. Changing or running checks
needs deploy permission.

## Gate timeline

Each deploy records its gate as a timeline: readiness, stable window,
cutover, drain, rollback pin, watch and rollback steps with a status, a
reason and a message. The deploy detail page shows it under **Roll out**,
refreshing until the release clears its watch, fails or is replaced.

```bash
levelrail-cli deploy status web --watch          # newest deploy, follow it
levelrail-cli apps deploys gate web dep_abc123   # one deploy, once
levelrail-cli apps deploys rollback-to web dep_abc123 --watch
```

`deploy status` exits `7` when the release failed its gate, tripped its
watch or was rolled back. The API is
`GET /api/v1/apps/{name}/deploys/{deployId}/gate` (`latest` works as the
id).

### Rollback images and outside cleanups

A tag alone does not stop `docker image prune -a`. So each pin on the control
plane's own server also gets a holder: a container that is created and never
started, with no network, no volumes and no published ports. Docker refuses to
prune an image a container references. Holders appear in `docker ps -a`, carry
the instance label, are hidden from app and container listings and cleanup,
and are removed with their pin or app. A holder does **not** survive
`docker system prune` or `docker container prune`, which remove stopped
containers first. Remote nodes get no holders.

An integrity check compares serving images and pins with the server. A lost pin
tag is restored when the image is still there. Otherwise the target is gone: you
get one inbox alert per loss, the rollback answers `410` with the commit to
rebuild (rerun that deploy), and automatic rollback skips it.

| Setting | Default | Meaning |
| --- | --- | --- |
| `images.rollback_holders` | `true` | Keep holders. Off removes them |
| `images.integrity_interval` | `1h` | How often to check. `0` turns the check off |
| `images.outside_cleanup_scan` | `true` | Read cron files and systemd timers for prune commands |

See it with `apps rollback-targets <app>` (state `protected`, `unprotected`,
`gone` or `registry`), `images integrity [--repair]`
(`GET`/`POST /api/v1/system/images/integrity`, root) and the `outside_cleanup`
system check. The schedule scan reads only `/etc/crontab`, `/etc/cron.*`, root's
crontab and the units of systemd timers, reports the file and the docker command
and nothing else, and changes nothing. In a container, on other systems or
without permission it reports unknown. A hardened unit or a non root install may
not be able to read root's crontab.

## Runtime settings and defaults

The four deploy timings are runtime settings. Each one resolves as the saved
value, then its environment variable, then the default, and a change applies
live. See [Runtime settings](/runtime-settings#deploys) for the limits.

| Runtime setting | Env | Default | What it sets |
| --- | --- | --- | --- |
| `deploy.drain_timeout` | `APP_DEPLOY_DRAIN_TIMEOUT` | `15s` | minimum time the previous release keeps serving after cutover |
| `deploy.previous_release_hold` | `APP_DEPLOY_PREVIOUS_RELEASE_HOLD` | `3m` | how long the previous release stays running as an instant rollback target, never shorter than the drain timeout |
| `deploy.stable_window` | `APP_DEPLOY_STABLE_WINDOW` | `10s` | how long a new container must run without a restart before it may take traffic |
| `deploy.watch_window` | `APP_DEPLOY_WATCH_WINDOW` | `5m` | how long the post-deploy watch runs after cutover |

The gate and watch thresholds are platform defaults from environment
variables, and each app can override them:

| Env | Default | What it sets |
| --- | --- | --- |
| `APP_DEPLOY_SUCCESS_THRESHOLD` | `2` | readiness passes in a row before a new container may take traffic |
| `APP_DEPLOY_WATCH_MODE` | `auto` | `off`, `notify` (alert only) or `auto` (alert and roll back) |
| `APP_DEPLOY_WATCH_MAX_RESTARTS` | `2` | restarts or exits in the watch window that trip the watch |
| `APP_DEPLOY_WATCH_ERROR_RATE` | `0.2` (20%) | 5xx share that trips the watch, once `APP_DEPLOY_WATCH_MIN_REQUESTS` (default `20`) requests have arrived |
| `APP_DEPLOY_WATCH_LATENCY_RATIO` | `2` | p95 multiple of the previous release that is a soft regression, also needing a `APP_DEPLOY_WATCH_LATENCY_MIN_DELTA` rise of `100ms`. A soft signal rolls back only with `APP_DEPLOY_WATCH_SOFT_ROLLBACK=true` in `auto` mode |
| `APP_DEPLOY_ROLLBACK_PINS` | `3` | past releases per app that stay pinned as rollback targets |

To see where a deploy stands against these gates, run
`levelrail-cli rollout state <app>`. It shows the health gate, the traffic
flip and the hold countdown of the newest release, using the app's own
settings. Add `--json` for the same data as one object.

## Per-app settings

Every `APP_DEPLOY_*` value above is the platform default. An app can
override the gate and watch thresholds in **Deploy settings → Deploy
safety**, with the CLI, or with `PUT /api/v1/apps/{name}/deploy-safety`
(deploy permission). A `null` field, an empty dashboard field or the CLI
value `default` inherits the platform default. Windows are capped at 30
minutes so one app cannot stall the reconcile loop.

```bash
levelrail-cli apps deploy-safety show web
levelrail-cli apps deploy-safety set web --stable-window 30s --success-threshold 3
levelrail-cli apps deploy-safety set web --auto-rollback false --watch-window default
levelrail-cli apps deploy-safety targets web
levelrail-cli apps watch set web --mode auto --watch-window 10m --latency-ratio 2
levelrail-cli apps watch get web
```

In **Deploy settings** the **Auto rollback** card holds the mode, window and
thresholds. An automatic rollback is recorded in the deploy history (reason
and the measured numbers) and in the audit log as `deploy.auto_rollback`.

## Digest-truthful deploys

A floating tag such as `nginx:latest`, `main` or `1.27` names different
content over time. If a platform compares tags or container names, a
redeploy of the same tag can report success while the old image keeps
running.

Every image deploy (dashboard, `apps deploy`, API, pipeline deploy step,
`build.type: image` in `app.yaml`) resolves the tag to its content
digest at deploy time and pins the desired image to it, for example
`nginx:latest@sha256:3f1c...`. For a multi-arch image the digest is the
manifest list, so each node still pulls its own platform. Because the
pinned reference is part of the container identity, new content always
gets a new container and goes through the normal blue-green, rolling or
recreate cutover.

Builds are identified by the local image ID the build produced. Rebuilding
the same commit with different content (a newer base image, different
build args) therefore replaces the container instead of silently keeping
the old one.

The application controller then checks that the running container's image
ID matches what the pinned reference resolves to on its node. If it does
not, the app is reported `Ready: False` with reason `ImageDigestMismatch`
and the previous release keeps serving. It never reports `Deployed` while
the running content differs.

### How the digest was obtained

Each deploy in the history carries a digest and a reason:

| Reason | Meaning |
| --- | --- |
| `Resolved` | The registry answered for the tag at deploy time. |
| `AlreadyPinned` | The reference already carried a digest (a rollback, or you deployed `image@sha256:...`). |
| `LocalBuild` | The image ID of the image this deploy built. |
| `PullFailedUsingCached` | The registry could not be reached, so the locally cached image for the tag was deployed. The dashboard marks this in amber. |
| `Unresolved` | Neither the registry nor the local cache knew the tag; the node resolves it when it creates the container. |

To refuse a cached fallback, deploy with pull:

```bash
levelrail-cli apps deploy web --pull              # re-resolve the current tag
levelrail-cli apps deploy web --image nginx:1.27 --pull
```

With `--pull` (API: `"pull": true`) a deploy fails with 502 when the
registry is unreachable instead of deploying the cached image.

A deploy stores the tag with the digest it resolved, for example
`nginx:latest@sha256:...`. Redeploying that same reference with pull resolves
the tag again. A digest you named yourself, or one you rolled back to, stays
pinned. In the dashboard, Redeploy pulls when the tag is not a version number.

`apps deploys list` shows the digest, the rollout state the controller
last observed (`serving` or `mismatch`) and any reason.

### Rollback

History rows store the pinned reference, so rolling back to a row deploys
exactly the content that row ran, even for a floating tag that has since
moved. Older rows that hold only a tag are re-resolved when you roll back to them.

## Stale-deploy guard

Webhooks can arrive out of order, and a slow build can finish after a
faster, newer one. Every automatic deploy (git push, release event,
pipeline deploy step, a released freeze hold) gets a per-app sequence
number when it is triggered, plus the commit ordering the git provider
sent (`before` and `after` SHAs and the head commit timestamp). When it is
about to write desired state it is compared, in the same transaction, with
the last deploy that actually applied:

- a deploy triggered earlier than one already applied is `superseded`;
- a push whose commit is the parent of the deployed commit, or whose
  commit is older by timestamp, is `superseded` with a `stale commit`
  reason;
- redelivery of the commit that is already deployed is allowed.

Manual deploys and explicit rollbacks are never rejected. They do advance
the sequence, so an older build still in flight cannot undo a rollback.
Superseded deploys show in the history with their reason.

## Freeze windows

A freeze window starts at every match of a 5-field cron expression,
evaluated in a timezone (default UTC), and lasts a duration. Windows can
be set per app and globally; both apply.

While a window is active:

- git push and release webhooks, and pipeline deploy steps, are **held**:
  recorded as `Held (frozen)` in the deploy history and replayed
  automatically once the window ends. If several deploys are held for one
  app, only the newest is replayed; the others are marked superseded.
  If the app's server is offline when the window ends, the deploy keeps
  waiting for it, see [Multi-node](/multi-node#what-an-offline-node-means-for-its-apps).
- manual deploys from the dashboard, CLI or API return 423 unless they
  carry an override with a reason. The reason is recorded on the deploy.

```bash
levelrail-cli apps freeze set web --cron "0 17 * * 5" --duration 64h \
  --timezone Europe/Berlin --reason "weekend freeze"
levelrail-cli apps freeze show web
levelrail-cli apps deploy web --image app:hotfix --override-freeze --override-reason "CVE fix"
levelrail-cli apps freeze clear web
```

In the dashboard, app **Deploy settings** has a **Deploy freeze** card, and
the deploy form asks for an override reason while a freeze is active.
Global windows are edited in **Settings > Deploy freezes**, under
**Fleet-wide windows**, or through `PUT /api/v1/settings/deploy-freeze`. Only
root can change them. Windows that come from vacation mode are listed there
and changed in vacation mode. The MCP server exposes `get_deploy_freeze`
read-only.

Held deploys are checked every `APP_DEPLOY_HELD_RELEASE_INTERVAL`
(default `30s`).

## Stop grace

When the reconciler stops an old container it sends `SIGTERM` and waits up to
`APP_RECONCILE_STOP_GRACE` (default `10s`) before Docker sends `SIGKILL`. Raise it
for apps that need longer to drain, for example `APP_RECONCILE_STOP_GRACE=45s`.
An invalid or non-positive value logs a warning and keeps the default.

## Holding the previous release

After a successful blue-green or rolling cutover the most recent previous
release's running containers are kept for `APP_DEPLOY_PREVIOUS_RELEASE_HOLD`
(default `3m`, `0` disables). That value is a floor: the release is kept for the longest of it, the app's drain timeout (default `15s`) and, when auto-rollback is on, the watch window (default `5m`), so a watch-triggered rollback still finds it running. With defaults and auto-rollback enabled, expect the hold to outlast 3 minutes. The window is measured from the newest
release's first container, so scaling up does not extend it. Only one
previous release is ever held: as soon as a newer previous release exists,
older running releases are removed, so deploying five times in a minute
leaves the current release plus one previous one, not five containers.
During the window a rollback to the held release is instant (no pull, no
cold start), and routes that still point at it keep working. Once the window
passes, the next reconcile removes it. Rolling deploys retire old replicas one at a time but keep the old release's first replica, the one ingress still dials, until the pass ends, so routing never points at a removed container. The `recreate` strategy never holds
anything, since it stops the old release before starting the new one.

`GET /api/v1/apps/{name}` reports `previous_release_held_until` (RFC3339)
while a release is held, and `levelrail-cli apps status <name>` prints it.

### How long it is held, and what you will see after a rollback

The previous release is held for `max(APP_DEPLOY_PREVIOUS_RELEASE_HOLD, APP_DEPLOY_WATCH_WINDOW)` (plus the drain timeout floor). With defaults that is the 5 minute watch window, because the 3 minute hold is shorter. Setting the hold higher than the watch window extends it; setting it to `0` does not shorten it below the watch window while auto-rollback is on.

A running previous release after a deploy, or a `levelrail-rollback/<service>:<attempt>` image tag in `docker images`, is expected. The tag is a local pin that keeps a rollback target's image from being pruned; it is a tag on an image, not a running container, and it is not a leak. Pins are retained on purpose so a rollback works without a pull.

A pinned rollback image can also back a retained deploy: for the newest `APP_DEPLOY_URL_MAX_COPIES` (default `1`) older successful deploys inside the last `APP_DEPLOY_URL_KEEP` (default `3`, `0` turns it off), a one-replica service named `<app>-<sha7>` can run that attempt's pinned image so the deployment can be opened at its own URL. It is created asleep and starts only on the first visit, so an `<app>-<sha7>-<hash>` container with a `levelrail-rollback/<app>:dep_...` image appears only while someone is using that URL. Apps with a named volume, a writable bind mount or a host port get none, and none is created when host memory is tight. It is stopped automatically by app sleep after `APP_DEPLOY_URL_IDLE_MINUTES` (default `5`) without traffic, and the journal shows `appsleep: app idle, stopped`. If it fails readiness `APP_DEPLOY_URL_MAX_UNREADY` times in a row (default `3`) the reconciler stops retrying and reports `RetainedDeployStopped`; resume it to retry. The syncer checks for new deploys every `APP_DEPLOY_URL_INTERVAL` (default `1m`).

## What visitors see during a deploy

The ingress never serves a bare `502` or a TLS error for a domain that was recently routed. When a deploy leaves a domain without a ready container (a `recreate` deploy, a crash, a restart), the domain keeps its route and its certificate for `APP_INGRESS_HOLD_WINDOW` (default `10m`) and answers a styled `503` with `Retry-After` and a page that reloads itself. A request whose container refuses the connection is retried for `APP_INGRESS_RETRY_WINDOW` (default `2s`) first, and with two or more replicas it moves to another replica immediately. When a deploy has to stop the old release first (a writable volume, a fixed host port or `recreate`), requests wait at the ingress and continue on the new release, behind the same access checks. They wait at most `deploy.hold_requests_seconds` seconds (default `30`, `0` turns it off) from the moment the old release begins to stop, and one app holds at most `deploy.hold_requests_max` requests (default `200`). Requests past either limit get the `503` page. Both are [runtime settings](/runtime-settings-deploys#deploy) and apply live. Apps behind a load balancer policy and apps spread over several servers do not hold requests. The windows that remain, with measured numbers, are listed in [resilience](/resilience#ingress-availability-windows-measured), and every knob is in [Edge limits, client IPs and failover](/domain-routing#edge-limits-client-ips-and-failover).

## Pinned host ports

An app with a pinned host port (`--host-port`) cannot run two releases at once, because the port can only be bound once. For these apps blue-green and rolling deploys stop the serving release, start the new one, and wait for readiness. This is a short outage (the new container's start plus its readiness time), not a zero-downtime cutover. If the new release fails to start or never becomes ready, the new container is removed and the previous release is started again on the same port, and the next attempt is delayed by `APP_DEPLOY_PINNED_PORT_RETRY` (default `5m`) so a broken image does not repeat the outage every reconcile pass. The condition reason is `PinnedPortHandoffBackoff` while waiting. The same stop-first handoff applies to a single-replica app that has a writable named volume or a writable bind mount that is not a socket, because two writers on one volume can corrupt a database or a Kafka log. Read-only bind mounts (config, certificates) and `/var/run/docker.sock` do not count as data. Apps with two or more replicas and apps whose only storage is read-only keep the full overlap and are unaffected. An app that only keeps uploads or cache on a volume can opt out with `volume_overlap: true` under `runtime:` in the app spec, or `x-levelrail-volume-overlap: true` on a compose service, so the old and new release overlap with no downtime. Operators can flip the default for every app with the runtime setting `deploy.stop_first_default` (default `true`); a service's own choice always wins. Never opt out a database or broker: when the image looks like one (postgres, mysql, redis, kafka and similar names), Levelrail records a `volume_overlap_stateful` warning event but still honours the choice. A fixed host port or stream port still forces stop-first, since it cannot be bound twice. While the new release waits for readiness the previous one is not restarted next to it; it comes back only after the new release fails. A rollout policy with `max_unavailable: 0`, or a `min_available` of at least 1, refuses the stop-first handoff (`RolloutBudgetForbidsStopFirst`) and leaves the serving release running. An app that must have one writer on a volume but has no host port or stream (a database, for example) should set `strategy: recreate`. A container that Docker starts without publishing the pinned port is removed and recreated (`PinnedPortNotPublished`) instead of being reported as healthy.

## Required secrets

A secret declared `required: true` that has no value fails the deploy with reason `RequiredSecretMissing` and leaves the serving release untouched, whichever way the deploy was triggered.

## Queue, cancel and rollback to a release

Deploys of one app run one at a time. A build or webhook deploy requested
while another deploy of the same app is running (or already queued) is
recorded as `queued` instead of failing or racing, and starts by itself
when the deploy ahead of it finishes or is canceled. Queued deploys survive a
control plane restart. `deploy-attempts` rows carry `queued_at`,
`queue_position`, `wait_reason` (for example `waiting for #dep_x`,
`freeze window until <time>`, `waiting for build capacity`) and `blocked_by`.
Held (frozen) rows report the same `wait_reason`. `GET /api/v1/deployments`
and its stream carry the same `queued_at`, `queue_position`, `wait_reason`,
`blocked_by`, `superseded_by` and `canceled_by` fields. Freeze windows and
protected-environment approvals behave exactly as before; a deploy pending
approval is still an approval, not a queue row.

`APP_DEPLOY_MAX_CONCURRENT` caps how many deploys run at once across all apps
(default unlimited); deploys over the cap wait as queued.

`POST /api/v1/apps/{name}/deploys/{deployId}/cancel` cancels a queued or
running deploy (same permission as triggering one) and records `canceled` with
`canceled_by`. A running build is stopped before it writes desired state, so
the serving release is never touched. Once a deploy has written desired state
it can no longer be canceled and the call answers `409`; roll back instead.

`PUT /api/v1/apps/{name}/cancel-superseded` (`{"enabled": true}`, default off)
lets a newer queued deploy replace older queued deploys of the same branch.
They become `superseded` with `superseded_by` pointing at the newer one. A
deploy that already started building is never canceled automatically.

`POST /api/v1/apps/{name}/deploys/{deployId}/rollback` redeploys the exact
content a past succeeded deploy recorded, pinned by digest or by its
[rollback pin](#rollback-pins), with its config, through the same freeze,
approval and readiness gates as a plain deploy. It answers `410` when the local
image was garbage collected, `409` when its tag now points at other content or
the row recorded no digest.

```bash
levelrail-cli apps deploys cancel web dep_abc123
levelrail-cli apps deploys rollback-to web dep_abc123
levelrail-cli apps cancel-superseded enable web
```

In the dashboard, the deploy history row menu has **Roll back to this** and
**Cancel deploy**, and app **Deploy settings** has the cancel-superseded
switch. The MCP server exposes `cancel_deploy`.

## What changed since the last deploy

`levelrail-cli apps deploys compare <app> --from ID [--to ID]` and the dashboard compare page list, besides config, env keys and commits: packages added, removed and changed (from the stored SBOMs), the image size on each side when both were built here, and migration hints. The hints are a configured pre-deploy command and commit messages that mention a migration; they are hints, not proof. Package names need app read access. When a side has no SBOM the response says so (`state` is `not_scanned` or `unavailable`) instead of showing an empty diff, and long lists are cut with `truncated` set. A successful deploy notification starts with a short summary of the same changes; env keys appear by name only, never by value.

## Cleanup never touches a rollback target

Pruning removes only dangling (untagged) images, and Docker itself refuses to remove an image a container still uses, even when its tag has since moved to newer content. A pinned rollback tag is never dangling, so it is never a candidate. Both properties are checked against a real daemon in `internal/docker/prune_images_live_test.go`: a pinned tag, an untagged image still backing a running container, and a truly orphaned image go in, and only the last one comes out. A rollback whose image is gone anyway answers `410` with an instruction to rebuild or redeploy from source instead of a half-working deploy. See [Rollback images and outside cleanups](#rollback-images-and-outside-cleanups). See [Delete and clean up](/deploying-apps-operate#delete-and-clean-up) for the container, volume and certificate reaper.

## Protecting an app

A protected app refuses deploys, rollbacks, config writes and deletion with HTTP 423 until someone unprotects it. See [Protected apps](protected-apps.md) for what is stopped and what stays allowed.

## How this is tested

`test/e2e/reconcile/deploy_safety_live_test.go` runs the real application
and ingress controllers on a real reconcile engine against Docker, with the
request metrics pipeline and the watch, while four clients hammer the
ingress. It deploys a good release, a release that exits inside its stable
window, and a release that answers 5xx until the watch rolls it back. The
fixture app drops in-flight requests on `SIGTERM`, so only a real drain
keeps them alive. A run on Docker Desktop: 2617 requests, 0 failed
(transport errors or proxy 5xx), the bad release's own 500s excluded. With
the drain turned off the same test loses requests at cutover.

## Limits

- On remote nodes reached over the agent transport the running image ID is
  not yet reported, so the controller cannot detect a mismatch there; the
  digest pinning itself still applies.
- Rollback pins are only made for apps on the control plane's own node;
  a remote node's images rely on the registry digest. Restart counts and
  start times are not carried over the agent transport yet, so on a remote
  node the stable window detects exits and OOM kills but not a restart the
  container survived.
- The drain and the cutover time used by the watch live in memory; after a
  control plane restart the hold falls back to container creation times.
- Digest resolution runs on the control plane's Docker daemon. A private
  registry needs a registry credential on the app.
- Apps created or edited through the plain app create/update and compose
  paths keep the image reference exactly as given until their next deploy.

## Troubleshooting

<AccordionGroup>
<Accordion title="Deployment was held by a freeze window">

**Likely cause:** A freeze window is active on the app, blocking automated deploys.

**How to confirm:** Check the deployment status in the dashboard or run `levelrail-cli apps deploys show <name>`. The status will show it is held.

**Fix:** Wait for the freeze window to end, or override it with a reason: `levelrail-cli apps deploys override <name> <deploy-id> "reason"`.

</Accordion>
<Accordion title="Automatic rollback was triggered">

**Likely cause:** The deployed image crashed within the post-deploy watch window (default 5 minutes), exceeded its memory limit, or had a high error rate.

**How to confirm:** In the dashboard, open the app and go to Deploys. A rolled-back deploy shows the reason in the timeline.

**Fix:** Fix the issue in the code and redeploy. Check the app logs with `levelrail-cli apps logs <name>` for crash messages.

</Accordion>
<Accordion title="Cannot roll back to the target image">

**Likely cause:** The image was garbage collected or is no longer in the registry.

**How to confirm:** Run `levelrail-cli apps deploys show <name>`. The failure code will be `rollback_target_gone`.

**Fix:** Redeploy from source (git push or `apps builds trigger`), or deploy a newer image tag. To keep more rollback images, increase `APP_DEPLOY_ROLLBACK_PINS` (default 3).

</Accordion>
</AccordionGroup>

### Still stuck

For all failure codes and their meanings, see [Deploy failures](deploy-failures.md). Run `levelrail-cli apps diagnose <name>` for system details.


## What a deploy changed

These are reports. None of them fails a deploy or rolls one back.

### Slower routes

```sh
levelrail-cli apps deploys slow-routes APP [DEPLOY]
```

Compares the average response time of each route in the hour before a deploy
with the hour after it. Route names never include query strings. A route with
too few requests on either side is counted as such and not judged.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_DEPLOY_SLOW_ROUTES_WINDOW` | `1h` | Time compared on each side |
| `APP_DEPLOY_SLOW_ROUTES_MIN_REQUESTS` | `20` | Requests needed on each side |
| `APP_DEPLOY_SLOW_ROUTES_PERCENT` | `50` | How much slower counts |
| `APP_DEPLOY_SLOW_ROUTES_MIN_MS` | `100` | Smallest rise that counts |

### API changes

```sh
levelrail-cli apps api-changes APP
levelrail-cli apps api-changes APP --capture
```

After a deploy the control plane reads the app's OpenAPI or Swagger JSON from
`APP_API_CONTRACT_PATHS` (`/openapi.json,/swagger.json,/v3/api-docs,/api/openapi.json`).
It keeps only methods, paths, required parameter names and status codes. A
removed endpoint, a new required parameter and a removed success status are
breaking. An app with no document is left alone. `APP_API_CONTRACT_MAX_BYTES`
(2 MiB) limits the document. `APP_API_CONTRACT_MAX_OPERATIONS` (2000),
`APP_API_CONTRACT_MAX_REQUIRED` (200 names per operation) and
`APP_API_CONTRACT_MAX_NAMES` (20000 in total) limit what is kept, and the result
says so when something was left out. `APP_DEPLOY_CHECK_MAX_BYTES` (2 MiB) limits
one stored result.

### Start page check

```sh
levelrail-cli apps deploys page-check APP [DEPLOY]
levelrail-cli apps deploys page-check APP --run
```

Reads the start page only, from the app's own container. It lists `http://`
addresses when the app has a domain, and adds up the uncompressed size of the
page and the scripts, stylesheets and images the app serves itself
(`APP_PAGE_CHECK_MAX_ASSETS`, 30). Files on other hosts are counted and not
requested.

Both readings happen once, within `APP_DEPLOY_CHECK_WINDOW` (10m) of a deploy.
Apps on a server that is only reachable through its agent cannot be read.
One app may take `APP_DEPLOY_CHECK_BUDGET` (1m) in all, and
`APP_DEPLOY_CHECK_CONCURRENCY` (2) apps are read at once. A run by hand answers
409 while the same app is being read and 429 while all places are taken.

Both read the container directly, so a password or access rule set on the app's
domain does not apply to them. Anyone with `read` on the app can then see its
endpoint paths, parameter and field names, status codes, asset paths and sizes,
even without that password. Page text, values and tokens in paths are not
stored: a path segment that looks like an id or a token is shown as `:id`.
Deleting an app for good removes its results.

### Queue history

```sh
levelrail-cli apps queues history APP DATABASE QUEUE --window 6h
```

Depth and oldest waiting age of each linked queue, recorded every
`APP_QUEUE_HISTORY_INTERVAL` (1m). A minute without a reading is a gap, not zero.
A queue is left out when its name is longer than `APP_QUEUE_HISTORY_MAX_ID_BYTES`
(200, prefix included) or when `APP_QUEUE_HISTORY_MAX_SERIES` (200) queues of
that database were already recorded that day.

### Secrets with a browser prefix

A build warns when a variable stored as a secret has a name such as
`NEXT_PUBLIC_` or `VITE_`. Secrets are not passed to the build, so it would be
empty in the browser. The warning names the variable, never the value.

### Export the API as a request collection

```bash
levelrail-cli apps api-collection APP --out app.postman_collection.json
```

Writes the stored document as a Postman v2.1 collection for common API clients. It holds paths and required names only, no tokens or example values. Set the `baseUrl` variable and add credentials in your client. Reading it needs the `read` ability (`GET /api/v1/apps/{name}/api-document`).
