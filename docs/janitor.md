---
title: "Automatic cleanup"
tag: "Beta"
description: Reclaim disk on the control plane node on a schedule, with preview and quarantine before anything is deleted.
"og:url": "https://docs.levelrail.com/janitor"
---

Builds and deploys leave data behind. The janitor removes what nothing uses, in small bounded passes, and records what it did. Open it from Settings, Advanced, Automatic cleanup.

Scheduled passes act by default, but only on unused data (see the table). Orphaned volumes are never deleted until you turn on "Delete volumes after quarantine". Turn on "Preview only" in the policy to make scheduled passes report without removing anything. A policy you saved earlier keeps its own setting.

## What it cleans

| Stage | Removes | Never touches |
| --- | --- | --- |
| Stopped containers | Stopped containers no app or database still wants | Any container the reconciler may restart, including the old version a deploy stopped until the new version has taken over |
| Dangling images | Untagged images Levelrail built only | Tagged images, which include every rollback target |
| Build cache | Idle cache past the age limit, and all idle cache when the cache is over its budget or disk is short | Cache an in-flight build holds |
| Orphaned volumes | Named volumes no app uses, after a quarantine | Database volumes (`db-*`), mounted volumes, volumes a live service or upgrade snapshot references |
| Old deploy attempts | Failed, superseded, canceled and held attempts past retention | Succeeded attempts, pinned rollback targets, each app's newest attempts |

Containers and images are cleaned only when free space falls below the disk budget (default 15%). Build cache, volumes and attempts are time driven and run every pass.

Pipeline artifacts already expire on their own retention (see [pipelines](/pipelines)), so they are not repeated here.

## Preview and quarantine

- Preview (`janitor run --dry-run`, or the Preview button) lists every candidate and changes nothing.
- An orphaned volume is first quarantined: the pass records when it was first seen. It is deleted only when the quarantine (default 14 days) has ended, "Delete volumes after quarantine" is on, and it is still unused. At most 5 volumes are deleted per pass. A volume that becomes referenced again leaves quarantine. Disk pressure never changes this: with "Delete volumes after quarantine" off, unused anonymous volumes are kept and the run says they were skipped.

## Run now and the disk alert

Run now does a forced pass: containers and images are cleaned even above the budget. When free space is below budget the page shows a warning with a "Clean up now" button, and the disk space fix in the Fixes list runs the same pass. Every pass that changes something is stored with the bytes it reclaimed.

## Disk autopilot and Docker networks

Under **Settings > Cleanup**, on the **Disk and Docker** tab:

- **Disk autopilot** shows whether it is on, free space and the last run. **Preview** first, then **Run now**. It removes unused images and build cache only, not volumes or containers.
- **Docker networks** shows the address pool in use and each network. **Remove unused** lists the networks before removing them. Use it when a deploy fails with "no free address pool".

## CLI

```
levelrail-cli janitor status
levelrail-cli janitor run --dry-run
levelrail-cli janitor run --if-needed
levelrail-cli janitor policy --dry-run=false --delete-orphan-volumes=true
```

To protect images or volumes from scheduled and manual passes, give patterns. `--keep-image` matches an image's tags, repo digests or ID, and `--keep-volume` matches volume names. Both take shell-style globs where `*` does not cross a `/`, can be repeated, and replace the saved list; pass `""` to clear it.

```
levelrail-cli janitor policy --keep-image 'ghcr.io/acme/*' --keep-volume 'pg-*'
levelrail-cli janitor policy --keep-volume ""
```

The MCP tool `get_janitor` returns the state and, with `preview`, a dry run.

## API

`GET /api/v1/system/janitor`, `GET /api/v1/system/janitor/runs`, `PUT /api/v1/system/janitor/policy` and `POST /api/v1/system/janitor/run?dry_run=true&force=true`. Changing the policy and running need a root token.

## Per-app image retention

Image cleanup, manual or scheduled, keeps the newest successful deploy images of each app. The global count is the `images.keep_per_app` setting. An app can set its own count from Deploy settings, Safety, Image retention, or with:

```
levelrail-cli images retention get web
levelrail-cli images retention set web --keep 5 --dry-run
levelrail-cli images retention set web --keep 5
```

A count is 0 (follow `app.image_keep`, then `images.keep_per_app`) or 2 to 1000, so the previous successful release always stays as a rollback target. The dashboard runs a dry run first and shows the count, size and names of what the next cleanup would remove before it lets you save.

Whatever the count, the cleanup never removes the running image, a pinned rollback target, an image used by a container, an image more than one app references (such as a shared base image) or an image a queued, held or running deploy needs. An app in a protected environment cannot go below the global count. Changes and removals are written to the audit log.

API: `GET` and `PUT /api/v1/apps/{name}/image-retention` (`{"keep": 5}`), and `POST /api/v1/apps/{name}/image-retention/preview` for the dry run, which never deletes. Setting the count and the preview need a root token, the same as image cleanup.

## Limits

- It cleans the control plane's own node. Other nodes keep using the per-node build center and image tools.
- Disk free is measured on the control plane data directory.

## Remote nodes

Each remote node gets a scheduled preview (`janitor.remote_interval_minutes`) that compares its unused images with a disk budget (`janitor.node_images_budget_gb`, or the node's own entry in `janitor.node_images_budget_overrides`). Over budget, the pass records the oldest unused images and what it would free in the node's cleanup history, and frees nothing. It removes only when `janitor.remote_execute` is on and the node has auto-clean enabled, using the same safe classes and fence tokens as the manual cleanup. Rollback images are never removed.

```
levelrail-cli janitor run --node <id>          # preview with the budget plan
levelrail-cli janitor run --node <id> --yes    # remove the safe classes
```

The doctor row "Node disk over budget" warns when the last pass found a node over budget.
