---
title: "Managing apps at scale"
description: Filter, tag, bulk-act on, clone and promote apps when you run dozens of them.
"og:url": "https://docs.levelrail.com/managing-apps-at-scale"
---

Once you run dozens of apps, you need ways to find them and act on several at once. This page covers filtering the list, environments and tags, bulk actions, cloning an app, and promoting a release from staging to production. You can do all of it from the dashboard, the CLI, or the API. Bulk actions and promotion are also MCP tools.

## Environments and tags

An **environment** (production, staging, or any name you create) belongs to a project. You put an app in one with `PUT /api/v1/apps/{name}/environment` or the bulk `set-environment` action. You can mark an environment **protected**, and then deploys and promotions into it need confirmation and approval. See [Projects, organizations, and environments](/projects-and-organizations).

**Tags** are free-form `key` or `key:value` labels that cut across projects. See [Tags](/tags) for the naming rules.

## The apps list

<img src="/assets/screenshots/apps-list-light.png" alt="Levelrail apps list showing all services across nodes at a glance" className="block dark:hidden" />
<img src="/assets/screenshots/apps-list.png" alt="Levelrail apps list showing all services across nodes at a glance" className="hidden dark:block" />

The dashboard list at `/apps` has a status strip (running, deploying, failing, stopped), a search box, environment chips, a tag filter, and a checkbox on every row. The list is virtualized, so hundreds of apps stay responsive.

**Saved views** store the current search, environments and tags under a name. They live in your browser's local storage, not on the server. The control plane has no per-user preference store, so a saved view is yours alone and is not shared.

Over the API:

```bash
curl "https://control-plane/api/v1/apps?environment=staging&tag=team:core&q=web&limit=50&offset=0" \
  -H "Authorization: Bearer $TOKEN"
curl "https://control-plane/api/v1/apps-summary?environment=production" \
  -H "Authorization: Bearer $TOKEN"
```

Apps you are not allowed to read (an IAM Deny on `app:<name>`) are left out of both.

## Bulk actions

Select apps in the list and use the bar that appears at the bottom, or from the CLI:

```bash
levelrail-cli apps bulk restart --tag tier:edge --dry-run
levelrail-cli apps bulk add-tag team:core --names web,api --yes
levelrail-cli apps bulk set-environment staging --env development
levelrail-cli apps bulk delete --tag scratch
```

Actions: `redeploy`, `restart`, `stop`, `start`, `add-tag`, `remove-tag`, `set-environment`, `move-to-project`, `delete`, `scale`, `rollback`, `rebuild-base-image`, `set-memory`, `set-cpu` and `set-env`. The last three take `512Mi`, `0.5` and `KEY=VALUE`; a raise is checked against project and team quota, and `--dry-run` shows each app's before and after.

`POST /api/v1/apps/bulk` takes `action`, one of `names`, `tag` or `environment`, an optional `value`, and `dry_run`. It always answers **207** with one result per app:

| Status | Meaning |
| --- | --- |
| `ok` | applied |
| `would_apply` | dry run, nothing changed |
| `denied` | your permissions do not allow this action on this app |
| `not_found` | no such app |
| `skipped` | not applicable (for example a redeploy into a protected environment, or a tag cap reached) |
| `error` | the action failed for this app |

Each app is authorized on its own against your abilities and IAM policies, so a denied app never blocks the rest and is never silently dropped. Up to `APP_BULK_CONCURRENCY` (default 4) apps run at once, and a request may name at most `APP_BULK_MAX_APPS` (default 200).

`delete` needs `confirm_names` equal to the exact set of target apps. The dashboard and CLI run a dry run first and fill it from the list you confirmed. Every deleted app gets its own audit log entry. `redeploy` skips apps in protected environments, so approval flows are never bypassed in bulk.

### Rebuild after a base image fix

When a base image tag moves, the attention feed lists the apps built on the old one, and the Apps page offers **Rebuild all**. From the CLI:

```bash
levelrail-cli apps bulk rebuild-base-image --dry-run
levelrail-cli apps bulk rebuild-base-image
```

Without a selector this covers every such app you may deploy. Each one rebuilds its running commit without cache, through the normal health gate, and `bulk.concurrency` builds run at a time. Other deploys start first and rebuilds leave one deploy slot free when the cap is above one. Apps that are protected, in a protected environment, inside a deploy freeze, waiting on a second admin approval, already deploying, or without a single git source are skipped with the reason. A rebuild still waiting in the queue is replaced by any newer deploy of its app, and canceled if the running image changes (for example by a rollback) or the app becomes protected.

### Rebuild on its own when the base image gets a security fix

This is off by default and set per app, in the **Base images** card or from the CLI:

```bash
levelrail-cli apps base-image auto-rebuild enable web --window-cron '0 3 * * *' --window-minutes 120
levelrail-cli apps base-image auto-rebuild status web
levelrail-cli apps base-image auto-rebuild disable web
```

An app is rebuilt only when all of this holds:

- Scheduled base image checks and [vulnerability scanning](/supply-chain) are on, and the scan shows the new base image has fewer findings than the one in use.
- The app's update window is open. The window is in UTC and is the same one [image auto-update](/image-auto-update) uses. Without a window any time is allowed.
- No deploy freeze, emergency lock or publish lock is active, and nothing that needs an approval applies: a protected app, a protected environment or a required second approval keeps the app on manual rebuilds.
- The app is healthy, and the running release has a pinned image on the control plane's node to go back to. Apps on other nodes have no such image, so they are not rebuilt automatically.
- The limits allow it: `base_images.auto_rebuild_max_per_hour` across the instance (0 turns the feature off everywhere) and `base_images.auto_rebuild_gap_hours` between two rebuilds of one app.

`status` names the condition an app is waiting for. The rebuild uses the running commit and the normal health gate. After `base_images.auto_rebuild_health_minutes` it is kept if the app is healthy. If the app fails, the previous image is restored, also during a freeze or outside the window, and the same fix is not tried again. A deploy made in the meantime always wins. Each start and outcome is in the audit log as `base_image.auto_rebuild`.

The MCP server exposes `bulk_apps` (mutating) and `bulk_delete_apps` (destructive, gated like other destructive tools).

### Apply pending changes to all

When apps are waiting for a restart to pick up saved changes, the apps list shows a banner with **Apply all**. It restarts those apps with the same checks as applying one app, and skips stopped apps, static sites and apps under a deploy freeze, with the reason. Applying all needs write access.

`GET /api/v1/pending-changes` lists the waiting apps, and `POST /api/v1/apps/bulk` accepts the `apply-pending` action (needs `deploy` on each app). Large batches need the same `confirm_count` as a restart.

## Copy deploy settings to other apps

Tune how one app deploys, then give other apps the same settings. In the dashboard, select the target apps and choose **Copy settings from**. From the CLI:

```bash
levelrail-cli apps copy-settings web --to api,shop
levelrail-cli apps copy-settings web --tag tier:edge --only rollout,deploy_safety --yes
levelrail-cli apps copy-settings web --tag tier:edge --only restart_schedule --spread 60 --yes
```

Without `--yes` the command prints the old and new value for each app and changes nothing. With `--yes` it writes exactly those values. An app that changed since the preview is skipped and reported, and one failed app does not stop the others, so you can run the command again.

| Setting | What is copied |
| --- | --- |
| `rollout` | surge, unavailable and minimum available replicas, deadline, minimum ready time and drain delay |
| `auto_rollback` | automatic rollback on a crash loop |
| `slo_rollback` | what happens on an SLO burn alert |
| `deploy_safety` | the app's own readiness, drain and watch thresholds |
| `cancel_superseded` | whether a newer queued deploy replaces older ones |
| `restart_schedule` | the scheduled restart, only when you name it |

- Copying never restarts or deploys an app. A copied restart schedule does restart the app later, at the scheduled time. `--spread 60` moves each app's restart by a fixed offset of less than 60 minutes, so they do not all restart together.
- Only values the source app sets itself are copied. A value that follows the instance default stays that way. `--reset` also clears the target's own value where the source uses the default.
- You need read access to the source app, and read and deploy access to each target. Protected apps and apps in a protected environment are reported and left alone.
- A rollout whose minimum available replicas do not fit a target's replica count is reported and not copied.
- Variables, secrets, domains and access settings are never copied.

`POST /api/v1/apps/{name}/settings/copy` takes `to` (`names`, or `tag`, `environment` and `project`), `sections`, `reset_empty`, `spread_minutes` and `dry_run`. To apply, send the `would_copy` rows of the dry run as `expected`.

## Clone an app

```bash
levelrail-cli apps clone web web-staging --preview
levelrail-cli apps clone web web-staging --domain-suffix stg --copy-secrets --environment env_abc
```

A clone copies the image, port, command, plain env, secret names, vault references, replicas, strategy, resources, health checks, hooks, egress policy, volume definitions, and project. Here is what it treats differently:

- Domains are never copied as is, because two apps must not answer the same host. By default the clone has none. `--domain-suffix stg` derives `web-stg.example.com` from `web.example.com`.
- Secret values are copied only with `--copy-secrets`, and only if you hold `read:sensitive`. Each value is decrypted and encrypted again under the new app's own key and slot binding.
- Volumes are recreated as new, empty volumes. `--with-data` copies the data of the volumes the app owns: it needs `write:sensitive` on both apps, refuses protected environments, keeps the clone on the source's node and starts it once the copy ends. A failed copy leaves the clone stopped. The source volume is read only, so a running source may be copied mid write; stop it first for a consistent copy.
- Scheduled tasks and deploy history are not copied, and neither is node placement unless `--with-data` is set.

## Promote a release

```bash
levelrail-cli apps promote web-staging --to env_prod --preview
levelrail-cli apps promote web-staging --to env_prod --include-env --confirm
```

The preview shows a diff before anything changes: image, replicas, resources, health, and the **names** (never values) of env keys that would be added, removed, or differ. Domains, ports, node placement, volumes and secret values are never touched. Applying sends the source's deployed image reference to the destination and starts a deploy through the normal deploy path. With `--include-env`, env keys the source added or dropped are applied too; keys both apps have keep the destination's own value.

Guardrails:

- Promoting into an environment named `production`, or any protected one, needs `--confirm`. Protected environments also go through deploy approval.
- A source that is unhealthy or whose last deploy failed is refused. `--force` overrides.
- Both apps get an audit log entry.

## Related

<CardGroup cols={2}>
<Card title="Tags" href="/tags">

Naming rules for the labels bulk actions select on.

</Card>
<Card title="Projects, organizations, and environments" href="/projects-and-organizations">

Where environments live and how protection works.

</Card>
</CardGroup>
