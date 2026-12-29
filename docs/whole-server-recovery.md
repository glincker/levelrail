---
title: "Whole-server recovery"
description: After restoring the control plane, pull every app volume and database back from its latest backup, with a dry-run plan and a per-resource report.
"og:url": "https://docs.levelrail.com/whole-server-recovery"
---

[Disaster recovery](/disaster-recovery) rebuilds the control plane. Whole-server recovery is the second half: it reads the restored control plane's apps and databases, finds the latest usable backup of each, and restores them.

## How it works

1. **Plan** (dry run, the default). For every database and every named app volume it picks the newest successful backup. A resource with no successful backup, or whose newest backup is older than `APP_REHYDRATE_MAX_BACKUP_AGE`, is blocked. Engines that keep nothing on disk are skipped.
2. **Run** restores the planned resources through the same restore runners as the per-resource restore routes, at most `APP_REHYDRATE_CONCURRENCY` at a time. Each resource gets its own status, so one failure does not stop the others.
3. **Report** shows the outcome per resource and the data loss window, which is the age of the oldest backup used. The last report is saved and survives a control plane restart.

A run overwrites live databases and volumes. It needs a root-scoped credential of an instance admin, asks for that person's password (and authenticator code), and is audited like any other root action. Agents can read the plan and cannot run or cancel.

## What the outcome means

After a run, the report gives each database and volume one result.

| Result | Meaning |
| --- | --- |
| `recovered` | The restore finished without error. The contents were not checked. Changes made after the backup are not in it. |
| `not_recovered` | The restore failed, was canceled, had too little disk space, or the backup was older than the age limit. |
| `no_backup` | No successful backup exists. |
| `nothing_to_recover` | The database engine keeps no data on disk. |
| `unknown` | It cannot be said, for example the restore is still running, was cut off by a restart, or was not attempted. Also used when the report is older than the last control plane restore. |

A dry run restores nothing, so it has no outcome.

## Order and safety

- Databases are restored first, then volumes.
- An app with a volume in the run, or one that reads a database in the run, is stopped first. It starts again when everything it needs is in. If an item failed, was canceled or was blocked, the app stays stopped and the report says what it waits for. An app you had already stopped stays stopped.
- A volume that already holds files is blocked until you name it with `--overwrite`. A volume that cannot be checked counts as holding files.
- When the work directory is short on disk, no further item starts. Finished items are kept.
- A control plane restart resumes an unfinished run without restoring finished items again.
- Compose service databases and mail stores are not part of this run. Restore them from their own backup pages.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_REHYDRATE_MAX_BACKUP_AGE` | `168h` | Oldest backup a run will use. `0` disables the check. |
| `APP_REHYDRATE_CONCURRENCY` | `2` | Restores running at once. |

## CLI

```bash
levelrail-cli control-plane rehydrate plan            # dry run
levelrail-cli control-plane rehydrate run --yes       # restore and wait for the report
levelrail-cli control-plane rehydrate status --json   # live or last report
levelrail-cli control-plane rehydrate run --cancel    # start no further restore
levelrail-cli control-plane rehydrate run --skip volume/web/cache --overwrite volume/web/data --yes
levelrail-cli control-plane rehydrate run --only-failed --item database/main --yes
```

`plan` exits 1 when any resource is blocked. `run` exits 1 when the result is partial or failed. Add `--allow-stale` to use backups older than the age limit, and `--no-wait` on `run` to return at once.

## Retry what failed

After a partial or failed run, restore only the resources that failed or were blocked:

```bash
levelrail-cli control-plane rehydrate run --only-failed --yes
```

Resources already restored are left as they are, so data they have received since is kept. Resources that were still in progress when the control plane restarted count as failed. The API takes `only_failed` on the run route.

## Dashboard

Settings, Recovery report: run a plan, confirm, and watch each resource's status. When the last run has failed or blocked items, **Retry failed** restores only those.

## API

| Route | Purpose |
| --- | --- |
| `POST /api/v1/control-plane/rehydrate/plan` | Dry run, changes nothing. |
| `POST /api/v1/control-plane/rehydrate/run` | Starts the restores, returns 202. 409 if a run is active. Takes `skip`, `overwrite`, `items` and `step_up`. |
| `POST /api/v1/control-plane/rehydrate/cancel` | Starts no further item. 409 if nothing is running. |
| `GET /api/v1/control-plane/rehydrate/report` | Live or last report, 404 before the first plan or run. |

## Limits

Restores need the master key to be set, because backup credentials are stored encrypted. Databases and volumes are restored from the control plane's own backup history, so a resource that never had a backup stays blocked.
