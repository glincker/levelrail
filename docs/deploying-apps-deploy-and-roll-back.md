---
title: "Deploy, watch and roll back apps"
sidebarTitle: "Deploy an image, watch the rollout cut over, diagnose a failed deploy and roll back to an earlier release."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-deploy-and-roll-back"
---

## Deploy and watch a rollout

To deploy a local directory with no git remote, see [Deploy from your computer](/deploy-from-cli).

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli apps deploy NAME --image IMAGE
levelrail-cli apps wait NAME      # block until the attempt converges, exit code says how it went
```

</Tab>
<Tab title="Dashboard">

Use the pinned **Trigger a deploy** form on the app. A git push also deploys when auto-deploy is on, see [Git integrations](/git-integrations).

</Tab>
<Tab title="API">

`POST /api/v1/apps/{name}/deploys` with the target image tag. It returns immediately, and the reconciler does the rollout.

</Tab>
</Tabs>

`apps wait` exits 5 when the deploy failed and 6 when it timed out, which makes it a CI gate. See the [CLI reference](/cli-reference#scripting---json-and-exit-codes) for every exit code.

### What a rollout does

An app's **Deploy settings** tab sets the strategy (`rolling`, `recreate`, or `blue-green`, with `blue-green` the default) and the replica count:

<img src="/assets/screenshots/app-deploy-settings-light.png" alt="Levelrail deploy settings with a blue-green strategy and two replicas" className="block dark:hidden" />
<img src="/assets/screenshots/app-deploy-settings.png" alt="Levelrail deploy settings with a blue-green strategy and two replicas" className="hidden dark:block" />

Rolling and blue-green follow the same core sequence: start the new container, wait for readiness, cut ingress to the new container, then drain and stop the old one.

```mermaid
sequenceDiagram
    participant Control Plane
    participant Old Container
    participant New Container

    Control Plane->>New Container: start container
    Control Plane->>New Container: poll readiness probe
    New Container-->>Control Plane: 503 (still starting)
    New Container-->>Control Plane: 200 OK
    Control Plane->>Control Plane: readiness passed
    Control Plane->>Old Container: remove from ingress routing
    Control Plane->>Old Container: drain connections (grace period)
    Control Plane->>Old Container: stop container
    Control Plane->>Control Plane: deploy complete
```

The reconciler tracks both containers until the old one exits. If the new container never becomes ready, the old one keeps serving and the deploy fails with a specific reason: `OOMKilledDuringReadiness`, `ExitedDuringReadiness`, or `ReadinessFailed`. The first two are reported the moment the container dies, instead of after the full readiness budget has been spent probing a dead address. The budget is 60 seconds by default and `health.readyTimeout` in `app.yaml` overrides it per service. The reason shows in the deploy history and in `levelrail-cli apps deploys list`. Guarantees around stale deploys, freeze windows, and a short hold of the previous release are in [Deploy safety](/deploy-safety).

### Live deploy view

Once a build starts, the deploy detail page (`/apps/{name}/deploys/{deployId}/logs`) shows a checklist of named steps above the raw build log:

```
✓ Detecting framework
● Building
○ Loading image
○ Deploying
```

It is fed by a server-sent events stream, `GET /api/v1/apps/{name}/deploys/{deployId}/steps`. Each event is `{ "step": string, "status": "running" | "done" | "failed", "timestamp": string }`. The log underneath still shows every build line. Reconnects are handled by `EventSource`, and receiving a step event twice is harmless. The stream only reports on the build flow. It never feeds back into the reconciler.

### When a deploy fails

A failed attempt opens with a **What went wrong** card: the failing stage, the recorded error, a likely cause with a suggested fix, and three actions: **View full logs**, **Retry deploy**, and **Roll back to last good** (shown only when an earlier attempt succeeded).

The cause is a heuristic match against a fixed rule table, not a diagnosis. It never changes the attempt's real status. The rules cover a missing environment variable, a port mismatch, a container killed for memory (OOMKilled or exit 137), registry auth, an image or tag that cannot be found, a health check timeout, a wrong Dockerfile path, a failed dependency install, and a few older npm, pip, heap, disk, and permission patterns. For the structured failure object that the API, CLI, and MCP tools return, see [Deploy failures](/deploy-failures). `levelrail-cli apps diagnose NAME` explains a failed deploy or crashloop and can apply a fix.

### Deploys across all apps

<img src="/assets/screenshots/deploy-history-light.png" alt="Levelrail deploy history view with one-click rollback" className="block dark:hidden" />
<img src="/assets/screenshots/deploy-history.png" alt="Levelrail deploy history view with one-click rollback" className="hidden dark:block" />

<Accordion title="Filters, derived fields, summary and stream">

`GET /api/v1/deployments` lists deploy attempts across every app the caller can read, newest first. It is cursor paginated (`limit` defaults to 50, maximum 200, pass `next_cursor` back as `cursor`). An IAM Deny on `app:web` hides web's deployments from the list, the summary, and the stream. The dashboard page is described in [Deployments page](/deployments-page).

- **Filters:** `status` (queued, held, awaiting_approval, building, ready, failed, canceled, rolled_back, superseded; comma separated or repeated), `app`, `branch`, `trigger` (git push, manual, rollback, api, preview, schedule, pipeline), `environment` (name or ID), `since` and `until` (RFC3339 or a duration such as `24h`, `7d`), `q` (commit message, SHA prefix, app name), `live=true` (only the release currently serving each app), and `pr` (previews of one pull request).
- **How fields are derived:** `rolled_back` is a succeeded deploy that a later rollback replaced (`rolled_back_by`). A rollback carries `rollback_of`, the attempt whose image it re-deployed. `held` is a deploy parked by a freeze window. `canceled` is a failed attempt whose error is a canceled context. `image_ref` pins the tag to a digest only when the digest is registry verified, and `digest_reason` says why when it is not. Commit message, author, and branch are recorded for git push deploys only. `steps` and the failing step are known only while an attempt runs, because step history is not persisted.
- **Summary:** `GET /api/v1/deployments/summary?window=24h` returns counts by status (window up to 30 days), `in_progress`, `needs_attention` (held plus digest mismatch), `failure_rate_24h`, median and p95 `duration`, and `per_day` for 14 days.
- **Stream:** `GET /api/v1/deployments/stream` is server-sent events of `{type: created|step|finished, step?, deployment}`. Only deploys that run through the build recorder emit events. A plain image redeploy appears in the list but not on the stream.

</Accordion>

From the CLI:

```bash
levelrail-cli deployments list --status failed --app web --since 24h --json
levelrail-cli deployments summary
levelrail-cli deployments watch
levelrail-cli apps deploys list NAME
levelrail-cli apps deploys compare NAME --from ID [--to ID]
levelrail-cli apps deploys bisect NAME --good ID --bad ID
levelrail-cli apps deploy NAME --image IMAGE --diff
```

When a release broke something and you do not know which one, `apps deploys bisect` takes a deploy that worked and one that did not and names the release to try next. Roll back to it, check, then repeat with another `--good` or `--bad` (or `--skip` if it cannot be tested) until one release is left. It never deploys by itself, and the rollback keeps its usual data warning. The dashboard has the same flow under the deploy history.

`apps deploy --diff` prints what the next deploy would change against the last successful one (image, ports, domains, limits, health, replicas, env keys) and exits without deploying. The same diff shows in the Deploy sheet before you confirm. Environment variable values are never shown, only which keys are added, removed or changed. The API is `GET /api/v1/apps/{name}/deploys/compare?pending=true` with an optional `image`.

The MCP tools `list_deployments` and `deployments_summary` are read-only.

### Kept releases, notifications and failure streaks

**Keep this release** on a successful deploy stops cleanup from removing the release or its image, so you can still roll back to it. **Stop keeping this release** undoes it.

**Notify me when it finishes** sends a browser notification if the tab is in the background when the deploy ends.

After several failures in a row, the deploy page says how many, names the first failure and links a comparison with the last successful deploy. In the log viewer, a search word starting with `-` hides lines that contain it.

## Roll back

<Tabs>
<Tab title="Dashboard">

Open the deploy history and press **Rollback** on the row you want, one click per row.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps deploys list NAME --branch main --author ada --status succeeded   # also --commit, --search, --limit
levelrail-cli apps deploys promote NAME DEPLOY_ID              # same as rollback-to: make a past succeeded deploy the live one
levelrail-cli apps deploys rollback-to NAME DEPLOY_ID          # exact image of a past succeeded deploy, pinned by digest
levelrail-cli apps rollback NAME --image IMAGE:OLDER_TAG       # or name the tag yourself
```

</Tab>
<Tab title="API">

`POST /api/v1/apps/{name}/deploys/{deployId}/rollback`, described in [Deploy safety](/deploy-safety#queue-cancel-and-rollback-to-a-release). In the dashboard this is the **Promote to production** button on any older succeeded deploy.

`GET /api/v1/apps/{name}/deploy-attempts` accepts `branch`, `author`, `commit` (SHA prefix), `status`, `q` and `limit` to narrow the history.

</Tab>
</Tabs>

Prior images are pinned, so garbage collection cannot remove a rollback target. See also [Rollback](/rollback).

Two related options:

- **Auto-rollback on crashloop** is opt-in per app and computes the last known-good tag itself: `levelrail-cli apps auto-rollback enable NAME`. An SLO burn variant is `apps auto-rollback-slo-burn set`. Both are covered in [Observability](/observability).
- **Deploy freeze windows** hold automatic deploys on a cron schedule: `levelrail-cli apps freeze set|show|clear NAME`.
