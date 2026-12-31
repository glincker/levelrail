---
title: "Environments"
description: "Instance-wide environments (dev, test, UAT, production, custom), the switcher, and moving apps and databases between them with approval for protected ones."
"og:url": "https://docs.levelrail.com/environments"
---

An environment labels where an app or database runs: development, test, UAT, production, or one you define. Environments are instance-wide, so the same four are available to every project. Tagging resources with an environment lets you filter the dashboard, protect production, and write access rules per environment.

Creating and renaming environments, the switcher, the database move route and the `levelrail-cli environments` commands are behind the `global-environments` experimental flag: set `APP_EXPERIMENTAL=global-environments` on the control plane (see [Experimental features](/experimental-features)). Without the flag on the CLI's side, those commands stop and name it. Existing per-project environments keep working with or without it.

## Built-in environments

Four environments exist on every instance and cannot be deleted.

| Name | Kind | Protected |
| --- | --- | --- |
| Development | `dev` | No |
| Test | `test` | No |
| UAT | `uat` | No |
| Production | `production` | Yes |

Upgrading an existing install adds these four and keeps your earlier environments, with their apps still tagged, as custom environments. An upgrade test covers this on a local database; it is not a real host run.

## Kinds

Every environment has a kind: `dev`, `test`, `uat`, `production`, `preview` or `custom`. Kinds are what [IAM policies](/access-control#iam-policies) and [AI control](/ai-control) match on, so a rule like "deny deploys on `environment-kind:production`" covers every production-kind environment, whatever its name.

`preview` is reserved for the environments Levelrail creates for pull request previews. You cannot create one, and you cannot change an environment to or from that kind.

## Create and manage

```bash
levelrail-cli environments list
levelrail-cli environments create --name Staging --kind custom --sort-order 25
levelrail-cli environments update env_abc --name "Pre-prod" --kind uat --protected
levelrail-cli environments update env_abc --protected=false
levelrail-cli environments delete env_abc --move-to env_dev
```

In the dashboard, open Settings, Environments. The list shows each environment's kind, whether it is protected, and how many apps and databases it holds.

Deleting:

- A built-in environment cannot be deleted (403).
- An environment that still has apps or databases cannot be deleted (409) unless you pass `--move-to`, which moves them to another environment first.
- Deleting a protected environment needs the `write:sensitive` ability, the same as turning its protection off. Without it the answer is 403.
- If the environment's project holds deletes for approval (`approvals.risky_projects`), an environment that still has apps is refused with 409 unless you pass `cascade=true`. Delete its apps first so each delete is held for approval.
- A bulk move with `--move-to` is refused if the source or the destination is protected. Move those one at a time so each gets its approval.

## Move an app or database

```bash
levelrail-cli apps move-env myapp env_dev
levelrail-cli databases move-env mydb env_dev
```

Pass an empty id (`""`) to remove the tag. In the dashboard, use the Change button next to the environment on the app's Overview.

A move into or out of a protected environment works differently:

1. Without `--confirm` the request is refused with 409 and nothing changes.
2. With `--confirm` it becomes a pending approval instead of moving right away.
3. A different person with the `deploy` ability approves it (Deploy approvals, or `levelrail-cli deploy-approvals`). The person who asked cannot approve their own request.
4. Only then does the app or database move.

```bash
levelrail-cli apps move-env myapp env_production --confirm
```

A move during a deploy freeze is refused with 423 unless you pass the freeze override. If the environment an app is leaving cannot be read, the move is refused rather than assumed unprotected.

To ship the same image from one environment to the next without a rebuild, see [Promotions and release notes](/promotions-and-releases).

## Protection

Mark an environment as protected to put deploys and moves behind approval:

```bash
levelrail-cli environments update env_abc --protected
```

An action held for approval reports that it is waiting for approval. Approve it in Approvals or with `levelrail-cli deploy-approvals approve <id>`.

Turning protection on or off works without the experimental flag. Deploys to a protected environment already needed confirmation and approval, and that has not changed.

A restart in a protected environment does not release the app's own saved changes. While an app has pending changes, a restart is refused with 409, and scheduled and alert-triggered restarts skip it. Deploy the app instead: the approved deploy also applies the saved changes. A file change with `apply=restart` is always refused there. An app with nothing pending restarts as usual.

Two cases are not seen as pending, so a restart still applies them: a changed shared variable of the project, organization or environment, and a saved secret of an app that has no record of its last applied configuration yet.

### Released settings and saved changes

When a release goes live, Levelrail keeps an encrypted copy of the settings it runs with: variables, secrets, shared variables, ports, command, labels, volumes and files. In a protected environment, or one whose deploys need approval, the app is always rebuilt from that copy. A stop and start, a wake, a crash, a lost container and a server move bring back what was released, and saved changes keep waiting for an approved deploy.

- `apps start`, a project start, a bulk start and a wake start the app with its released settings. The answer says how many saved changes still wait.
- An administrator (root) can release the changes with the start instead: **Release and start** in the banner on the app page, or `apps start <app> --release-changes`. Both list the changes first, and are refused if something was saved after the list was shown. The audit log records `app.start_released_changes`.
- A change to a shared variable of the organization, project or environment, or to an attached integration, waits too. The list names it under shared variables.
- `apps status <app>`, `apps inspect <app> pending-changes` and the `released` field of `GET /api/v1/apps/{name}/pending-changes` show when the settings were released and the names of what waits, never values.
- If the copy cannot be decrypted while changes wait, a container that still exists keeps running and is restarted after a crash, but no new one is created, and the app says why. It never falls back to the saved changes. In an environment without approval a rotated secret or renewed certificate drops such a copy and restarts the app on its saved settings.
- Restarting a stopped app, with its project, in bulk or as part of a compose app, releases nothing: its next start still uses the released settings. An approved compose deploy also recreates members that still wait for an earlier saved change, and leaves stopped members stopped.
- A volume the last release mounts counts as in use and moves with the app, also when a saved change already removed it. An app whose copy cannot be read is not moved.
- Resources, health checks and replicas apply live and are not part of the copy. Passwords of linked databases, buckets and other platform credentials are always the current ones.

What happens to a secret in the copy:

- An ordinary edit waits for the next release.
- A rotation (scheduled, **Rotate now**, or a new value rotated in by an administrator) replaces the old value in the copy at once. The previous value leaves the copy when its grace period ends.
- A deleted secret stays in use until the next release and is dropped then. To stop using a leaked value now, rotate it.
- The copy is encrypted with the app's own data key, is re-encrypted when that key is rotated, and is deleted with the app. A copy that no longer opens does not hold up that rotation: it is dropped with an event on the app, and if saved changes wait, the app does not start again before a deploy. It is in control plane database backups, encrypted like stored secrets.

An app has no copy until its first new container after the upgrade to a version that keeps one. Restoring a deleted app starts without one too. Until the next release such a stopped or sleeping app with pending changes is not started without approval:

- `apps start` and the compose service start are refused with 409. A project start and a bulk start skip the app and say why.
- A request, a schedule or a scheduled job does not wake or start it, and it is not put to sleep or stopped by office hours while changes are pending.
- If the control plane was down over both an office hours stop and start, only the latest of the two applies; the older one is recorded as skipped.
- While a sleeping app is held, its page, `apps sleep status` and the `wake_hold` field of `GET /api/v1/apps/{name}/sleep` say why. The sleep history gets one failed wake for the hold, not one per request, and visitors only see that the app is not available.
- To bring it back, ask an administrator to start it. An approved deploy does not start a stopped app. It does not lift the refusal for others either, because the approval does not record which settings it covered.
- An administrator (root) starts it with `apps start`, a project start or a bulk start. That releases the saved changes without approval. The response says so and the audit log records `app.start_released_changes`.

An app with nothing pending starts and wakes as usual.

Without a copy, some operations recreate or start a container from the saved settings and can make pending changes live without approval:

- restoring a volume, which stops the app and starts it again
- moving an app or its volumes to another server, or draining a server
- power returning after a UPS stop
- resuming an app that its spend cap stopped
- the restart after a secret rotation
- the restart of linked apps after a database password or bucket change
- verifying an imported app, or turning on its routing, which starts the app
- replacing a container that was lost or no longer matches its app
- a change saved right after a start or during a wake, before the new container exists, or while a start waits for an offline server

With or without a copy, a change saved after a deploy was approved but before its container exists goes live with that deploy.

Deleting a protected environment, or a project or organization that contains one, needs `write:sensitive`. A cascading delete of a project, environment or organization skips any app that is app-protected, sits in a protected environment, is held for approval, or that the caller may not write to. Skipped apps are listed in the `207` response and the container is kept.

## Switcher and filters

With the flag on, the dashboard header has an environment switcher. Choosing an environment filters the apps, databases, deployments and approvals lists, and the choice is remembered in your browser and reflected in the URL as `?environment=`.

The same filter works on the API and CLI. It accepts an environment id or name:

```bash
curl -H "Authorization: Bearer $TOKEN" "https://<control-plane>/api/v1/apps?environment=production"
levelrail-cli apps list --environment production
levelrail-cli databases list --environment production
```

The approvals list filters by environment id only.

## Environment variables

Per-environment variables and secrets work for these environments the same way they do for project environments. See [Projects and organizations](/projects-and-organizations) if you use per-project environments too.

### Copy chosen keys between environments

To bring a few keys from one environment of a project into another, use `levelrail-cli environments env copy <to-env> --from <env> --key K [--key K] [--overwrite] [--dry-run]`, or tick the differing rows in the environment compare view and choose Copy. The dry run lists each key as add, overwrite or skip first. A key that already exists in the target is skipped unless you overwrite. Values are copied on the server and never returned; a secret key arrives as a secret. You need write access to the target and read access to the source, and both must be in the same project. Each copy is audited as `environment.env.copy` with key names only.

## Why production behaves differently from staging

The environment compare view has a card, App settings differences. It pairs the apps of two environments of one project by name and lists what differs in health check, memory and CPU limit, port, deploy strategy, volume paths, processes and the names of each app's own variables. Variable values are never read into the response. Each difference is marked as worth a look or usually on purpose (domains, replicas, labels, host port). An app you cannot read shows as not found or not visible to you, and apps that share one name are not paired.

When one app of a pair has a health check and the other has none, you can copy it after seeing the old and new value. The write is refused if the target changed since you looked. It does not redeploy or restart anything: readiness applies at the next deploy, a liveness check starts right away. No copy is offered onto a locked app or an app in a protected environment. Change those on the app's own page.

```bash
levelrail-cli environments compare env_stg env_prod --project proj_abc --exit-code
levelrail-cli environments compare env_stg env_prod --project proj_abc --copy-health shop-production
levelrail-cli environments compare env_stg env_prod --project proj_abc --copy-health shop-production --confirm PLAN
```

The API is `GET /api/v1/projects/{id}/environments/settings-diff?a=&b=` with `read`. With `--exit-code` the command exits 1 when something is worth a look.

## API

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/environments` | `read` |
| `POST` | `/api/v1/environments` | `write` |
| `PATCH` | `/api/v1/environments/{id}` | `write` |
| `DELETE` | `/api/v1/environments/{id}` | `write` |
| `POST` | `/api/v1/environments/{id}/env/copy` | `write` (and `read` on the source) |
| `PUT` | `/api/v1/apps/{name}/environment` | `write` |
| `PUT` | `/api/v1/databases/{name}/environment` | `write` |

A copy without `read:sensitive` on the source declares secret keys with no value. It skips a key that holds a plain value on the target, even with overwrite.

Create takes `{"name", "kind", "protected", "sort_order"}`. A move takes `{"environment_id", "confirm", "override_freeze", "override_reason"}` and answers 409 (needs confirmation), 202 with a pending approval, 423 (freeze) or 200.

## Next steps

<CardGroup cols={2}>
<Card title="Access control" href="/access-control">

Roles, guest visibility and policies per environment.

</Card>
<Card title="AI control" href="/ai-control">

Limit agents to chosen environment kinds.

</Card>
</CardGroup>
