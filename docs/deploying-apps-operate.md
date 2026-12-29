---
title: "Operate a running app"
sidebarTitle: "Lifecycle actions, exec, per-service logs, scheduled tasks, cleanup of leftovers and removing nodes for a running Levelrail app."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-operate"
---

## Operate a running app

### Lifecycle actions

| Action | What it does | Not to be confused with |
| --- | --- | --- |
| Deploy | Points the app at a new tag and returns immediately | Restart, which changes no image |
| Rollback | The same call as deploy, given an older tag | A separate undo mechanism, which does not exist |
| Promote | Points a sibling app in another environment at this app's current image | Deploy, which targets this app |
| Restart | Recreates the container from the same image. The only way to force a recreate without an image change | Deploy or rollback, which act only when the image changes |
| Stop | Sets `Suspended`, and the reconciler stops the container on its next pass | Delete, which removes the desired state |
| Start | Clears `Suspended` | Create |
| Delete | Removes the app from desired state and stops its containers and ingress route. `204` means the containers are gone. `202` (`teardown_pending`) means the app is deleted but the node was unreachable or a stop failed: a tombstone retries the teardown on every reconcile pass until it succeeds, including when an offline node comes back | Stop, which keeps the app |

Restart gets a fresh `restart_nonce` folded into the container name hash, so "same image, new nonce" looks like a change to the cutover logic and the usual readiness-gated rollout applies.

In the dashboard, each row of the Apps list has an actions menu with Restart, Stop or Start, Redeploy, View logs, View deploys, and Open domain (only when the app has a domain). Stop asks for confirmation. Redeploy re-triggers the current image tag, and lands in the approvals queue when the environment requires approval. The app header has the same Restart, Stop or Start, and Redeploy buttons, plus Promote, Clone, and Delete. The empty Apps list and the welcome screen offer **Create app**, **Browse templates**, and **Connect Git**.

### Container restart policy

Long-running app containers get a Docker restart policy so apps come back after a host reboot or a Docker restart. It is the runtime setting `containers.restart_policy`: `unless-stopped` (default), `on-failure` or `no`. Change it in Settings, Runtime settings, Deploys card, or with `levelrail-cli settings runtime set containers.restart_policy no`. On a small host (1 GB), many apps starting at boot at once compete for memory; `no` leaves the start order to the control plane's sequential start. A change applies to containers created on the next deploy or recreate, and existing containers keep their old policy.

### One-off commands and the terminal

`POST /api/v1/apps/{name}/exec` runs one command and returns its result.

- **Input:** `command` is required. `args` is optional and never shell interpreted (raw argv). `timeout_seconds` may shorten but never extend the 30 second server ceiling.
- **Output:** `stdout`, `stderr`, and `exit_code`, capped at 1 MiB (`truncated: true` past that). A nonzero exit code still returns HTTP 200, because the exec worked and the command failed.
- **While restarting:** if the app has no running container (a restart or rollout), the call waits up to `APP_EXEC_WAIT_FOR_RUNNING_SECONDS` (default 30, `0` turns it off) for it to come back. Past that it answers 409 with a `Retry-After` header.
- **Permission:** the `root` ability, not `deploy`. Exec can be switched off per app (it is on by default) with `levelrail-cli apps exec-access disable NAME`, and a disabled app answers 403.

<Warning>
Secrets are injected as plaintext env vars when the container is created, so `env` inside a shell reads them back. Exec sits at the same trust tier as node management, not deploy.
</Warning>

```bash
levelrail-cli apps exec NAME -- ls -la /app          # exits with the command's real exit code
levelrail-cli apps exec NAME --interactive [-- sh]   # a real terminal
```

The interactive terminal is `GET /api/v1/apps/{name}/terminal` over WebSocket: a full PTY with resize, a shell kept alive across requests, arrow keys and Ctrl-C working, behind the same `root` gate. In the dashboard, the **Exec** tab shows the terminal above the one-shot runner. The one-shot endpoint is deliberately not a shell. A remote command stuck on a container-side read is not guaranteed to stop the instant the timeout fires, only the HTTP handler is guaranteed to return on time.

### Debug a version that will not start

An app that exits at once has no container to open a terminal in. A debug copy is a new container of the same version that waits instead of running the start command, so you can look at files and run the command by hand.

In the dashboard, press **Debug this version** on the app overview while the app is failing, or on the page of a deploy whose container stopped. The drawer shows the original start command to paste. From the CLI:

```bash
levelrail-cli apps debug NAME                      # the current version, removed when the shell ends
levelrail-cli apps debug NAME --deploy DEPLOY_ID   # the version of one deploy
levelrail-cli apps debug NAME --keep --ttl 1h      # keep it for later
levelrail-cli apps debug NAME --list               # then --attach ID or --stop ID
```

- **What it gets:** the app's image, variables, secrets and network.
- **What it never gets:** domains, published ports, volumes, host folders, devices or added capabilities. Data in volumes is not visible in it.
- **Permission:** the same as exec: the `root` ability on the app, and exec access on. Start, attach, stop and removal are written to the audit log.
- **Limits:** 30 minutes, 512 MB of memory, one CPU core and two copies per app by default. Change them with the `debug_copy.*` [runtime settings](/runtime-settings-deploys#debug_copy). A lower memory or CPU limit on the app wins.
- **Cleanup:** a copy is removed at its time limit, when the app is deleted or when exec access is switched off, also after a control plane restart.

A copy is refused when the image has no `/bin/sh` and `sleep`, when the deploy was never approved or its image is no longer on the server, when the app has an outbound network policy, and when the app runs on another server or on a Kubernetes cluster.

The API is `POST` and `GET /api/v1/apps/{name}/debug-copies`, and `DELETE /api/v1/apps/{name}/debug-copies/{id}`. Open the terminal with `GET /api/v1/apps/{name}/terminal?debug_copy=ID`.

### Scale, restart and read logs per service

A multi-service app keeps each service as its own app named `<app>-<service>`. The CLI takes the service key so you do not have to spell that out:

```bash
levelrail-cli apps scale shop web=3 worker=1      # replicas per service, all keys checked first
levelrail-cli apps restart shop --service web     # recreate one service only
levelrail-cli apps logs shop --service web --since 10m -n 100
levelrail-cli apps run shop --service worker -- bin/migrate
```

In the dashboard, the **Services** tab of a multi-service app has a replica stepper with Apply and a Restart button on each row. Apply sends the full service resource with the new replica count, so the server's own limits and errors show next to the control; Restart asks for confirmation first. Both need the deploy ability. A single-service app has no such column (use Scale on the Resources tab).

`apps logs` follows live by default when stdout is a terminal and you gave no search flag; `--no-follow` prints stored entries instead. Piped output and `--json` never follow, so scripts keep the same stable output. To keep a slice of stored logs, give the window and a file: `--until` is an alias for `--to` (an RFC3339 end time; passing both is an error), and `--file` writes the entries to a file instead of stdout.

```bash
levelrail-cli apps logs shop --from 2026-11-19T22:00:00Z --until 2026-11-19T23:00:00Z --q error --file shop-errors.log
```

The file is created with mode 0600 and is never overwritten: if it already exists the command fails with `open --file` and the reason. `--file` counts as a search flag, so it prints stored entries rather than following live, and it uses the same format flags (`--json`, `--output`) as stdout.

The same actions are in the API (`PUT /api/v1/apps/{name}`, `POST /api/v1/apps/{name}/restart`, `GET /api/v1/apps/{name}/logs`, `POST /api/v1/jobs/runs`). See [Jobs](/jobs#run-a-command-with-apps-run) for `apps run`.

### Restart one instance

To restart a single replica, open the app's **Containers** page and choose **Restart** on a running instance. The others keep running. From the CLI, take the id from `levelrail-cli apps containers <app>`:

```bash
levelrail-cli apps instances restart <app> <id>
```

The API is `POST /api/v1/apps/{name}/containers/{id}/restart`. It is refused for an instance that is not running, for an app with sidecars (restart the whole app), and when stopping the instance would leave fewer ready replicas than the app requires.

### Resume an app that was held back

When an app has been held back for crashing repeatedly, the condition on its page has a **Resume** button. Fix the cause first (the logs link is next to it). The API is `POST /api/v1/apps/{name}/resume` and needs the `deploy` ability.

### Leave a note on a deploy

Add a one line note such as "do not roll back to this" from the deploy's drawer on the Deployments page, or with the CLI. An empty note removes it.

```bash
levelrail-cli apps deploys note <app> <deploy-id> "do not roll back to this"
```

### Scheduled tasks

A scheduled task runs an argv command, with no shell, inside an app's currently running container on a standard 5-field cron expression. It is cron inside a container.

```bash
levelrail-cli apps scheduled-tasks create NAME --schedule "0 3 * * *" [--concurrency-policy forbid] -- ./cleanup.sh
levelrail-cli apps scheduled-tasks list NAME
levelrail-cli apps scheduled-tasks run NAME ID
```

The dashboard's **Jobs** tab does the same, and adds fresh-container runs, run history, retries and catch-up: see [Scheduled jobs](/scheduled-jobs). `update` is a full replace: resupply `command`, `schedule`, and `concurrency_policy`, not only the field you are changing.

Each task tracks `last_run_at`, `last_run_status`, `last_run_output`, and a `consecutive_failures` counter (the input for `scheduled_task_failure` alert rules). Every run is also kept as a history row with its status, exit code, duration and output tail (see [Scheduled jobs](/scheduled-jobs)); `levelrail-cli jobs history APP` lists them.

`POST .../scheduled-tasks/{id}/run` (CLI `run`) uses the exact code path of a real cron tick. It dispatches from a background goroutine and returns `202 Accepted` right away, not when the command finishes.

`concurrency_policy` decides what happens when a run is due while the previous one is still going:

| Policy | Behavior |
| --- | --- |
| `allow` (default) | Starts the new run regardless. |
| `forbid` | Skips the new run and records a distinct `skipped_concurrency` status. |
| `replace` | Cancels the in-flight run (recorded as `replaced`) and starts the new one. Cancellation is best effort: it closes the exec stream, and a command that ignores that keeps running, because the Docker Engine API has no "kill this exec" call. |

## Delete and clean up

Deleting something never relies on a single best-effort call. Every path that removes containers (delete an app, move it to another node, prune a stale compose service, tear down a preview, drain a node) first records a tombstone and clears it only when the containers are confirmed gone, so a failed stop retries on every reconcile pass and shows up as `teardown_pending`. A tombstone for a node that was since removed from the fleet is dropped instead of retrying forever.

### What an app leaves behind

Some things belong to an app but live outside it: the webhook in its repository, DNS records, alert rules, its status page entry and uptime monitors for its domains. A plain delete keeps them. Look first, then choose:

```bash
levelrail-cli apps delete storefront --plan                      # shows them, deletes nothing
levelrail-cli apps delete storefront --cleanup all               # removes them with the app
levelrail-cli apps delete storefront --cleanup webhook,alerts    # or only some kinds
```

The delete dialog in the dashboard has the same choice under **Also remove**, and lists the apps under **Still used by** that name this one in their start order, links or plain variables. Variable values are never shown, and values in secret storage are not checked. Apps you may not see are only counted.

| Kind | Removed when | Stays when |
| --- | --- | --- |
| `webhook` | Levelrail added it, at exactly the address it was added with | You added it by hand, or it is not known who did |
| `dns` | Levelrail created the record; it goes when the undo window ends | Any other record |
| `alerts` | The rule watches this app or one of its domains | Another app serves the same domain |
| `status` | The entry shows this app, its domain or its monitor | Another app serves the same domain |
| `monitors` | It checks exactly a host of this app | Another app, static site or standalone domain serves the host, or a status page entry that stays still shows it |

Nothing is removed before the delete succeeded, so a refused delete, or one that waits for approval, changes nothing. An approved delete keeps the choice, and the approver sees it in the dashboard, the CLI, the chat message and the email. What stayed or was not confirmed is shown to the approver. You can only remove what you could remove directly: without write access to the status page or the monitors, those are reported as kept.

The answer lists each item as `removed`, `kept` with the reason, or `unclear` when the git host did not confirm in time. The app is deleted either way. The CLI exits with 9 when a removal failed or was not confirmed. DNS records are reported as `scheduled` while an undo is possible. Repeat the same delete to finish alert rules, status entries or monitors that failed. Check an unclear webhook in the repository settings, the answer holds its full address.

Restoring the app within the undo window does not bring back removed alert rules, status entries, monitors or the webhook. The delete names them in `will_not_restore`. The app's [previews and branch deploys](/preview-environments) are removed with it and are not restored either.

The API is `GET /api/v1/apps/{name}/removal-plan` and `DELETE /api/v1/apps/{name}?cleanup=webhook,alerts,status,monitors` (or `cleanup=all`). DNS records keep their own option, `remove_dns=true`.

### Projects, environments and organizations

<Warning>
By default deleting a project, environment or organization only removes the label: its apps and databases keep running, detached. To tear everything inside down too, pass `cascade=true`.
</Warning>

```bash
levelrail-cli apps projects delete --cascade PROJECT_ID
levelrail-cli apps environments delete --cascade ENV_ID
levelrail-cli apps organizations delete --cascade ORG_ID
```

The dashboard delete dialogs have an **Also delete everything inside** checkbox. The API is `DELETE /api/v1/{projects|environments|organizations}/{id}?cascade=true`. Apps go first, then databases, then the container itself is removed last. If anything cannot be removed (a database still used by an app outside the scope, a database error) the response is `207` with the per-resource result, the container is kept, and repeating the same request resumes where it stopped. Before any app is removed, a project that holds deletes for approval (`approvals.risky_projects`) refuses a project or organization delete with 409, and a protected environment in scope needs `write:sensitive` (403 without it). Apps that are protected, in a protected environment, held for approval or not writable by you are skipped and reported in the `207` result. Compose stack down answers 409 when a member app is in a project that holds deletes for approval; delete the apps one by one so each is held. Database data volumes and app volumes are kept, they show up under leftovers below.

Add `cleanup=all` (or a list of kinds) next to `cascade=true` to also remove [what each app leaves behind](#what-an-app-leaves-behind). The project dialog offers it once **Also delete everything inside** is on. Without `cascade=true` it is refused, because the apps keep running.

### Leftovers and the orphan reaper

A reaper compares what exists on every node with desired state and removes what nothing accounts for, so a crash between "delete desired state" and "stop the container" cannot leave something running forever. It looks at three kinds of leftovers:

| Kind | Removed when | Never removed |
| --- | --- | --- |
| Container | Created by this control plane, named like an app or database container, and its app or database is gone, or the app now lives on another node and a running copy exists there | A container of a live app (including older releases the reconciler retires itself), another instance's container, anything with an unrecognized name, an app whose teardown is pending |
| Volume | Opt in with `APP_ORPHAN_REAP_VOLUMES=true`: an `app-` volume no desired state references and no container mounts | Database data volumes (`db-` prefix), mounted volumes |
| Certificate | Stored for a hostname the ingress layer no longer serves | A certificate for any served host, or a wildcard that could cover one |

A resource is removed only after it has stayed orphaned for the grace period, counted from the first pass that saw it. Each removal writes an audit log entry (`REAP`, actor `orphan-reaper`). A pass removes at most `APP_ORPHAN_MAX_REMOVALS` resources, and removes nothing at all while no app or database exists, so an empty database read cannot wipe a node.

```bash
levelrail-cli containers orphans             # what is left over and where it stands against the grace period
levelrail-cli containers reap --dry-run      # what a pass would remove right now
levelrail-cli containers reap                # one pass now
```

The same view is in **Settings, Containers** in the dashboard. The reaper runs on the reconcile loop (at most every `APP_ORPHAN_INTERVAL`). Remote nodes are scanned through their agent for containers and networks; volumes are only scanned on the control plane's own node. An unreachable node is reported and skipped, never treated as empty.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_ORPHAN_REAPER` | `on` | `on`, `dry-run` (record and report only) or `off` |
| `APP_ORPHAN_GRACE` | `15m` | Containers |
| `APP_ORPHAN_CERT_GRACE` | `24h` | Certificates, long so a domain that comes back keeps its certificate |
| `APP_ORPHAN_VOLUME_GRACE` | `168h` | Volumes |
| `APP_ORPHAN_REAP_VOLUMES` | `false` | Opt in to automatic volume removal |
| `APP_ORPHAN_MAX_REMOVALS` | `20` | Removal cap per pass |
| `APP_ORPHAN_INTERVAL` | `1m` | Minimum time between passes |

Changing or removing an app's domain drops its route on the next ingress pass, and its certificate is removed by the reaper after the certificate grace period.

### Removing a node

`DELETE /api/v1/nodes/{id}` is refused (`409`) while apps or databases are placed on the node, or while it holds a database copy or a model (remove those first; a drain does not move them). Drain it first (`POST /api/v1/nodes/{id}/drain`), which moves every placement. Draining an unreachable node still works: the placements move, and the leftover containers on the dead node are dropped from the retry list when the node is deleted. If the node later re-enrols, the reaper removes any copy of an app that now lives elsewhere. Volumes are not moved by a drain: an app with data on a dead node needs `apps set-node NAME NODE --with-volumes` while the node is still reachable, or a restore from backup.

## Cards for apps without a visual UI

In card view, apps classified as `api`, `worker`, `cron` or `database` get a compact service card in the preview area instead of a thumbnail. It shows readiness, replicas, the last deploy age, and for APIs the readiness path when one is set. Cron cards show the next and last run with the last run status, and database cards show the engine from the image name. Only data already in the apps list is used, so no latency, uptime or restart figures appear. The table view shows the same kind as a small chip next to the name.
