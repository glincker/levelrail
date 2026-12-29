---
title: "Deploy failures"
description: The structured failure object every failed or blocked deploy carries, and what each failure code means.
"og:url": "https://docs.levelrail.com/deploy-failures"
---

A deploy that fails, is held, or does not become healthy carries one structured `failure` object. The same object comes back from the API, the CLI and the MCP tools, so a person and an agent read the same explanation.

```mermaid
flowchart TD
  Sig["Raw signals:<br/>deploy status, reconcile condition reason,<br/>build/container logs, crashloop flag"] --> C{"Failure classifier"}
  C -->|matches a known class| Code["Structured failure object<br/>(code, cause, failing_step,<br/>log_excerpt, suggested_fix, retryable)"]
  C -->|no class matches| Diag["Runtime cause analysis<br/>(same path as apps diagnose)"]
  Diag -->|matches| Code
  Diag -->|still no match| Unknown["code: unknown<br/>(log excerpt still included)"]
```

```json
{
  "code": "dockerfile_error",
  "cause": "The Dockerfile is invalid or a file it references is missing from the build context.",
  "failing_step": "building",
  "log_excerpt": "failed to read dockerfile: open Dockerfile: no such file or directory",
  "suggested_fix": "Check build.path and build.baseDirectory in the app spec ...",
  "docs_url": "/deploy-failures#dockerfile_error",
  "retryable": false,
  "deploy_id": "da_8f2c",
  "app": "web",
  "at": "2026-09-26T10:02:11Z"
}
```

`log_excerpt` is the last relevant lines, capped and passed through the same secret redaction as the rest of the platform. Set `APP_FAILURE_EXCERPT_LINES` (default 20) and `APP_FAILURE_EXCERPT_BYTES` (default 4000) to change the caps. `retryable` is true when running the same deploy again can succeed without changing anything (a transient registry error, a freeze window that ends). Unrecognised failures get code `unknown` with the excerpt so nothing is hidden.

## Where to read it

- API: `GET /api/v1/apps/{name}/deploys/{deployId}` (`deployId` may be `latest`), and the additive `failure` field on `GET /api/v1/apps/{name}/deploy-attempts`, `GET /api/v1/deploys/failed`, `GET /api/v1/deployments` (next to the existing `error_summary`) and `GET /api/v1/apps/{name}/diagnose`.
- CLI: `levelrail-cli apps deploys show <name> [deploy-id]` (add `--json` for the raw object). `apps diagnose` prints it too.
- MCP: `get_deploy` (a deploy id or `latest`), and the `failure` field of `diagnose_app_failure`, `list_deployments` and `list_failed_deploys`.

The first stage is a table of known classes. When none matches, the runtime cause analysis behind `apps diagnose` is consulted before falling back to `unknown`.

When several classes match one log, the most specific wins (the table is ordered most specific first) and the others are listed in `also_matched`. ANSI colour codes are stripped before matching, and only the last 5000 log lines are scanned. The deploy page timeline shows each stage with its duration and marks the stage that failed; `apps deploys steps <name> <deploy-id>` prints the pipeline steps in the terminal.

To try it, deploy `test/fixtures/failing-build`: it fails with `lockfile_out_of_sync`.

## Waiting for a deploy

`GET /api/v1/apps/{name}/deploys/{deployId}` also returns an `outcome`: `in_progress`, `healthy`, `failed`, `canceled`, `superseded` or `blocked` (held by a freeze window or an approval). It is keyed on that one deploy: a container that reports serving this deploy's image is healthy, and rollout failures only count for the app's newest deploy, so a later restart or deploy cannot change an earlier deploy's result.

- CLI: `levelrail-cli apps deploys wait <name> [deploy-id] [--timeout 10m]` blocks and prints the final status plus the failure. Exit codes: 0 healthy, 7 failed, canceled, superseded or blocked, 6 timeout. Without a deploy id the newest deploy is resolved once and followed by id. The older `apps wait` keeps its flags and exit codes (5 failed) and now also pins the deploy it started on.
- MCP: `wait_for_deploy` blocks at most `APP_MCP_WAIT_WINDOW_SECONDS` (default 55) per call, because MCP call timeouts are shorter than deploys. When the deploy is still running it returns `{"status":"in_progress","poll_again":true,"deploy_id":"..."}`: call again with that `deploy_id` until `poll_again` is false. `APP_MCP_WAIT_POLL_SECONDS` (default 2) sets the poll period.

## Why did this deploy fail

`levelrail-cli deploys why <deploy-id>` prints a short verdict for one deploy: `oom_killed`, `exit_nonzero`, `health_failing`, `new_log_patterns`, `no_signal` or `ok`, plus the exit code, the last health check and the top log patterns that did not appear in the last good deploy. `--json` prints the same verdict as JSON. The deploy page shows it as the "Why did this deploy fail" panel, with a "View raw logs" link.

```
levelrail-cli deploys why 2f9c1a7e
```

To read the logs behind a verdict, `levelrail-cli apps logs <app> --collapse` folds runs of identical consecutive lines into one entry with a count and the first and last time. The stored lines are untouched, and leaving `--collapse` off (or turning Collapse off in the dashboard log viewer) shows every raw line.

This does not change the failure code below, and it does not fix anything. It only reads what was already recorded for the deploy.

## Failure codes

### dockerfile_error
The Dockerfile is invalid or a file it references is missing. Check `build.path` and `build.baseDirectory`, fix the syntax, and make sure every `COPY` source is committed and not excluded by `.dockerignore`. A repo with no Dockerfile builds with `build.type: railpack` (`--build-type railpack`), which a manual rebuild does not remember.

When a build fails because the Dockerfile path in the git source is wrong, the failed deploy's diagnosis lists the Dockerfiles the repository really has and offers a **Build from this one instead** fix. Applying it updates the build settings and starts a new build.

### dependency_install_failed
A dependency install step in the build failed. Read the failing command in the excerpt, fix the lockfile or version pin, and confirm the package registry is reachable from the [build node](/build-node-routing).

### build_step_failed
A command in the build, such as a Dockerfile `RUN` line, exited with an error that is not a dependency install. Read the failing step in the excerpt and fix that command.

### compile_error
The application code failed to compile (tsc, Next.js, go build, cargo, javac). The excerpt shows the compiler line with the file and position. Fix it, confirm it builds locally, then redeploy.

### build_config_error
The build could not tell what to build or run: a script the build calls is missing from `package.json`, or no start command was detected. Add the script or set an explicit start command or Dockerfile in the [app spec](/app-spec-reference).

### build_out_of_memory
The build was killed for memory. Give the build node more memory, lower build parallelism, or build a smaller target.

### build_timeout
The build passed its time limit. Retryable. Enable the remote build cache or split slow stages.

### image_pull_failed
The image could not be pulled: wrong name or tag, or the registry denied access. Check the name and add or refresh the registry credential.

### registry_auth_failed
The registry rejected the credentials or none was supplied for a private registry (`no basic auth credentials`, `unauthorized: authentication required`). Add or refresh the registry credential for that host and check its token scope and expiry.

### registry_rate_limited
The registry refused a pull with `toomanyrequests` or HTTP 429 because the pull limit was reached. Docker Hub counts anonymous pulls per IP address, so a shared server runs out quickly. Add a Docker Hub access token under Integrations so pulls are authenticated, check the remaining quota with `levelrail-cli registry-credentials status <id>`, or wait for the window to reset. Retryable.

### platform_mismatch
The image targets a different CPU architecture than the node (`exec format error`, `no matching manifest for linux/amd64`). Build for the node's platform or pick a tag that publishes it.

### lockfile_out_of_sync
A locked install refused to run because the lockfile is missing or stale (`npm ci can only install packages when ... are in sync`, `ERR_PNPM_NO_LOCKFILE`). Run the install locally, commit the lockfile, and keep it out of `.dockerignore`.

### port_not_listening
The container started but nothing listens on the configured port. Bind `0.0.0.0` on the spec port (the `PORT` env var is injected) or fix the spec port.

### health_check_failed
The container never passed its readiness check. Confirm `health.readiness.path` answers quickly, or raise `health.readyTimeout` for a slow start.

### container_crashed
The container exited or is restarting. Read the excerpt for what happens right after start (bad command, missing file, config error), then fix and redeploy or roll back.

### oom_killed
The running container was killed for exceeding its memory limit. Raise the memory limit or reduce usage.

### missing_env
A required environment variable or secret has no value. Set it on the app and redeploy.

### env_contract_blocked
The app's [env contract](/env-contract) is not met and `env.contract.mode` is `block`, so the deploy stopped before any container changed. The message lists key names and reasons, never values. Set or correct the keys in the env editor and redeploy.

### predeploy_snapshot_failed
The app's [pre-deploy snapshot](/predeploy-snapshot) mode is `require` and a database or volume could not be backed up, so the deploy stopped and the previous release keeps serving. The message names the database and the backup error. Fix the backup target (`levelrail-cli backup-targets test <id>`) or the database, then redeploy.

### registry_push_failed
Pushing the built image failed. Retryable. Check the registry credential, repository permissions and reachability.

### disk_full
The host ran out of disk, or the build disk preflight found less free space than `APP_MIN_BUILD_DISK_MB`. Prune unused images and build cache, then retry. Deploys, backups and pulls are also refused before they start when the data or Docker volume is below `APP_DISK_CRITICAL_FREE_MB`; use **Free space now** on the System status page.

### node_out_of_room
The node's capacity guard refused the deploy or build before it started, so the running version keeps serving. The attempt is recorded as refused with the guard's reason. Free space on the node, or open Nodes, then Capacity, to review the limits, then retry.

### docker_unreachable
The control plane could not reach the Docker daemon on the target node. Retryable once the daemon is back.

### build_engine_unsupported
The container engine has no BuildKit (Podman), so Dockerfile and Railpack source builds cannot run. Set `APP_BUILDKIT_IMAGE` to a BuildKit image pinned by `sha256` digest so Levelrail can start a managed builder (a rootless image on Podman), deploy a prebuilt image, or run Docker for source builds. See [container runtimes](/container-runtimes).

### git_host_unreachable
The git host could not be reached and the commit is not in the source cache. Retryable: redeploy a known commit, roll back, or use **Deploy from cache**. See [Deploying through git host outages](/git-host-outages).

### source_not_cached
Deploy from cache was requested but the cache does not hold the commit. Deploy it once while the git host is reachable, or raise `APP_SOURCE_CACHE_MAX_BYTES` and `APP_SOURCE_CACHE_MAX_AGE` if it was pruned.

### source_fetch_failed
The source could not be fetched from the git repository: the branch or commit is gone, the access token is wrong or expired, or the repository was not found. Check the branch and URL, then reconnect the git source or replace its token and redeploy.

### image_corrupt
The image or one of its layers is corrupt or incomplete on the node. Retryable: redeploy so it is pulled or rebuilt again, and prune the node's image cache if it repeats. See [Resilience](/resilience).

### freeze_window_hold
The deploy is held by a freeze window. Retryable: it is released when the window ends, or redeploy with an explicit override and a reason.

### approval_pending
The deploy waits for an approval. An approver approves or rejects it under deploy approvals.

### scan_gate_blocked
The supply chain scan gate blocked the release. Fix the vulnerable packages or record a reasoned override.

### rollback_target_gone
The rollback image was garbage collected. Redeploy from source and raise the retained rollback image count.

### built_image_missing
The image this control plane built for the app was removed from the server (for example by an image prune) before its container started. No registry or credential is involved, so the control plane does not try to pull it. The condition reason is `BuiltImageMissing`. With `deploys.rebuild_lost_images` on (the default), a git source deploy (push webhook, poll or schedule) is rebuilt from the same commit once, through the deploy queue, freeze windows and approvals; the new deploy points back at the lost one and the app timeline records why. Otherwise redeploy the app.

### unknown
No known class matched. The excerpt and the full deploy log (`apps deploys logs <name> <deploy-id>`) are the source of truth.

## Automatic retry

A git deploy (push webhook, poll or schedule) that failed on a registry rate limit (`registry_rate_limited`), an unreachable git host (`git_host_unreachable`), a registry push error (`registry_push_failed`) or an unreachable Docker daemon (`docker_unreachable`) is retried by the control plane. Nothing else retries: a failed build, a Dockerfile or lockfile error, a full disk, a corrupt image, a failed health check, a bad config, a rollback and a deploy you canceled each stay one attempt.

A retry is a new attempt that points back at the failed one (`rerun_of`) and carries `retry` with its number, the maximum and the failure class. It waits in the normal deploy queue with a growing delay (the backoff doubles each time and adds up to 25 percent jitter), so freeze windows and the emergency lock still apply. It never carries a freeze override. Any newer deploy of the app replaces a waiting retry, and canceling the queued retry ends the chain. An app in a protected environment is not retried, because each deploy there needs a person's approval. A deploy whose pre-deploy command already ran is not retried, so a migration never runs twice. A failure that is being retried raises no notification; the last attempt's outcome does.

Runtime settings control it, each applies to the next failed deploy: `deploys.auto_retry` (the switch, on by default), `deploys.auto_retry_max` (default 2, 0 turns it off), `deploys.auto_retry_backoff_seconds` (default 60), `deploys.auto_retry_max_wait_seconds` (total wait cap), `deploys.auto_retry_max_in_flight` (retries waiting across apps) and `deploys.auto_retry_registry_cooldown_seconds` (spacing per registry). A retry keeps its original deploy order, so it never overwrites a newer deploy, and it is refused for tag deploys, after the deploy step started, and when the environment became protected. See [Runtime settings](/runtime-settings#deploys). `levelrail-cli apps deploys show <app> <id>` prints the retry state.

## Fix and retry from the deploy page

Some failures offer a button that repairs the cause and runs the deploy again:

- `disk_full`: **Free disk and retry** asks you to confirm, then removes stopped containers, dangling images, unused anonymous volumes and build cache. Running containers, tagged images and named volumes are kept.
- `build_out_of_memory` on a server with no swap: **Add swap and retry** adds a swap file and rebuilds.

## Retry what one outage broke

When a registry, git host or Docker was down, several deploys fail for the same reason. After it is repaired:

```bash
levelrail-cli apps deploys failed --retry --dry-run
levelrail-cli apps deploys failed --retry
```

The plan is grouped by cause and shows the image each app has now. After you confirm (or pass `--yes`), deploys run one at a time and each result is printed. The command exits non-zero when any retry failed.

- Without `--code`, only `registry_rate_limited`, `registry_push_failed`, `git_host_unreachable` and `docker_unreachable` are retried.
- A cause counts only when the control plane's own error shows it. A matching line in an app or build log does not, and a rollout counts only when creating the container failed.
- Only builds from a webhook, manual, poll, schedule or PR comment deploy with a recorded branch are rebuilt. Uploads and git pushes are skipped.
- `disk_full` and `node_out_of_room` need `--code`. The command shows the control plane server's free space and cleans nothing.
- A failed image deploy or rollout runs the same image again. A failed build is rebuilt from its branch, which can hold a newer commit than the one that failed.
- Skipped: apps with a newer deploy, stopped apps, protected apps and apps in a protected environment. Compose apps are listed with `compose redeploy`.
- Rollouts that failed after the build are found on apps that show as needing attention. An app that does not is not covered.
- After two retries in a row fail with the same outage cause, the rest are not tried.

## Repair a failed deploy

A repair session turns one failed deploy into typed proposals, applies the one you approve, redeploys and checks the result. It uses the same deterministic rules as the diagnosis. No model is called and a repair never writes to your repository. For a change in the repository itself, see [Fix a build with a pull request](#fix-a-build-with-a-pull-request).

1. Open a session from the failed deploy: the "Fix-it repair" panel on the deploy page, or `levelrail-cli apps repair <name>`.
2. Review a proposal. It is an environment variable edit, a port, memory limit or health path change, a plain redeploy, or advice only.
3. Approve it: `levelrail-cli apps repair <name> --session ID --approve N --rev R --wait` (the command is printed with the proposals, and a session that changed since you read it is refused). A value the proposal asks for is given with `--input env.NAME=VALUE`.

### Permissions and safeguards

Opening and approving need `deploy` on the app. The change and the redeploy then run as ordinary requests made with your credentials, so a settings change also needs `write`, and resource policies, protected environments, deploy approvals, deploy freezes, agent limits and the audit log apply as if you had made them by hand. Agents cannot approve a repair.

- A protected environment needs `--confirm`, and the redeploy then waits for a deploy approval. A failed build in a protected environment cannot be repaired this way.
- During a freeze nothing is changed unless you pass `--override-freeze --override-reason TEXT`.
- If the change is refused, nothing is saved and the attempt is not counted. If the change is saved but the redeploy is refused, the attempt is counted and the session says so.

### When a repair counts as fixed

The session reports `fixed` only when the repair deploy is still the newest one, its release is healthy, every app condition passes and it has stayed that way for the settle time. A failed or timed out release is reported as not fixed. Once the attempt cap is reached the session stops as `exhausted`, and reopening it does not reset the count. The result is recorded when the session is read (dashboard, CLI or API).

| Runtime setting | Default | Meaning |
| --- | --- | --- |
| `fixit.repair_max_attempts` | `3` | Approved fixes one session may try. |
| `fixit.repair_settle_seconds` | `30` | How long a release must stay healthy. |
| `fixit.repair_verify_timeout_seconds` | `900` | How long a release may take to become healthy. |

Values you type for a proposal are applied and never stored in the session. Log lines are not copied into it.

### API

`POST /api/v1/apps/{name}/repairs` (body `deploy_id`, optional), `GET /api/v1/apps/{name}/repairs`, `GET /api/v1/apps/{name}/repairs/{id}`, `POST /api/v1/apps/{name}/repairs/{id}/approve` (body `proposal`, `inputs`, `confirm`, `override_freeze`, `override_reason`) and `POST /api/v1/apps/{name}/repairs/{id}/close`.

## Troubleshooting

### Failure is not listed above or unclear from the code

**Likely cause:** The failure is either `unknown` (no classifier matched), or it is a transient issue that resolved itself.

**How to confirm:** Run `levelrail-cli apps deploys show <name>`. The failure code will be listed, and the excerpt will show the last relevant log lines.

**Fix:** Read the excerpt for context, then run `levelrail-cli apps deploys logs <name> <deploy-id>` to see the full log. The log contains the source of truth for what went wrong.

### Failure is transient and can be retried

**Likely cause:** The app has a failure code marked as retryable, such as `build_timeout` or `docker_unreachable`.

**How to confirm:** Check the structured failure object returned by the API or CLI. The `retryable` field will be true.

**Fix:** Redeploy the app. For `build_timeout`, enable the remote build cache or split slow build stages. For `docker_unreachable`, wait for the Docker daemon to be ready.

### Rollback target is gone

**Likely cause:** The rollback image was garbage collected, or older than the retained images.

**How to confirm:** The failure code will be `rollback_target_gone`.

**Fix:** Redeploy from source (git push or `apps builds trigger`). To keep more rollback images in the future, increase `APP_DEPLOY_ROLLBACK_PINS` on the control plane.

### A built image disappeared right after the build

**Likely cause:** Something outside the control plane, such as a scheduled `docker image prune`, removed the freshly built image before its container was created.

**How to confirm:** The failure code is `built_image_missing` and the app timeline shows an `image_rebuild` or `image_lost` event.

**Fix:** Stop the outside cleanup from removing images in use, or exclude the app's images from it. The control plane rebuilds the same commit once by itself when `deploys.rebuild_lost_images` is on (`levelrail-cli settings runtime set deploys.rebuild_lost_images true`); after that, redeploy by hand.

### Still stuck

For the structured failure object with all fields, check the API response: `GET /api/v1/apps/{name}/deploys/{deployId}`. Read the failure's `suggested_fix` field for specific guidance. If the issue persists, run `levelrail-cli apps diagnose <name>` for system information.

### Fixes matched from the build log

When a build fails, the log is also matched against common errors (registry timeouts, out of memory, no space left, missing credentials, a missing base image, peer dependency conflicts, missing modules, an old Go image, permission errors). Each match is a typed fix under `failure.fixes` with a `kind`: `rerun` (the dashboard shows a Retry button), `raise_memory`, `free_disk`, `set_secret` or `edit_source` (each links to the page where it is applied). `levelrail-cli apps deploys show` prints them as `match:` lines.

### A build left running after a restart

If the control plane stops while a deploy is running (an out-of-memory kill, a crash, a host reboot), the build dies with it. On the next start every attempt still marked running is settled before the queue drains: it is marked failed with the reason `interrupted: the control plane restarted while this deploy was running`, the app gets a timeline event and an attention item, and queued deploys stay queued and run again. A deploy that had already written desired state is not failed: it is marked succeeded and the reconciler finishes the rollout. A rebuild of the image that was already live cannot be told apart from one that never got there, so it is marked failed too.

A stuck running deploy can also be canceled by hand. When no build in this control plane owns it and it started longer ago than `deploy.orphan_grace_seconds` (default 120, `APP_DEPLOY_ORPHAN_GRACE_SECONDS`), cancel finishes it as canceled with the reason `orphaned: no build is running for this deploy`. Inside the grace window cancel answers 409, so a deploy that is only just starting is never canceled by mistake. Deploy the app again afterwards.

## Fix a build with a pull request

Some failed builds need a change in the repository. For these causes the failed deploy page shows the exact file change with an "Open pull request" button:

| Cause | Change |
| --- | --- |
| The build uses the wrong Node version | `engines.node` in `package.json`, or the `FROM node:` lines of your Dockerfile |
| No start script was found | `scripts.start` in `package.json`, from a `start:prod` script, a known framework, `main` or a common entry file |
| Railpack cannot work out how to build the project | A new Dockerfile for a recognised Go, Spring Boot, Quarkus or Micronaut project. After merging, set the build method to Dockerfile |
| A language or base image is past end of life (no failed build needed) | The `FROM` lines and version files of the branch. See [Language versions](/language-versions) |

From the CLI, `levelrail-cli apps repair <name> --repo-fix` prints the change, and the command to open the pull request.

- The change comes from fixed rules. No model is called, and build log text is never copied into the change or the pull request.
- The pull request goes from a new branch into the branch the app deploys from. That branch is never written to and nothing is merged for you.
- Opening needs `write:sensitive` on the app, and reading the change needs `read:sensitive`. Agents cannot open it.
- Only the app's own git connection is used: its access token, its selected connection, or the GitHub App when the app was connected with it. An ssh deploy key cannot open a pull request.
- If the file changes after you looked at it, the request is refused and you review the new change. A file that looks like it contains a credential is not shown or written.
- Works for https repositories on GitHub, GitHub Enterprise Server, GitLab, Gitea, Forgejo, Bitbucket Cloud and Azure DevOps. On GitLab it opens a merge request.
- Outside GitHub the app needs its own access token or a selected connection on the same host, with permission to write to the repository. A self-hosted instance is recognised once an account on it is connected under Settings, Git connections.
- An Azure DevOps connection is used only for repositories of its own organization. The token needs **Code (Read & write)**.
- Bitbucket Server (Data Center) is not supported.
