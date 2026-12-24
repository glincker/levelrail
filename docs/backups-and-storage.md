---
title: "Backup targets, registry credentials and volumes"
sidebarTitle: "Backups and storage"
description: "Set up S3 compatible backup targets, registry credentials and scheduled database and volume backups with retention."
"og:url": "https://docs.levelrail.com/backups-and-storage"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/aws-amazon-simple-storage-service/default.svg" alt="Amazon S3" title="Amazon S3" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/minio/default.svg" alt="MinIO" title="MinIO" width="24" height="24" /></span></div>

This guide covers three related resources:

1. Backup targets: S3-compatible buckets where database and app volume backups are stored.
2. Registry credentials: authentication for pulling private images from external registries.
3. The built-in registry: Levelrail's own `registry:2` container for pushing and caching images locally.

All three share one pattern: an external system that needs a working credential, which you test on demand instead of finding out it is broken mid-deploy or mid-backup. For the database side of backups (restore, point-in-time recovery, verification), see [Managing databases](/managing-databases). For backing up the control plane itself, see [Control plane backup](/control-plane-backup) and [Disaster recovery](/disaster-recovery).

## Prerequisites

- A control plane with a master key. Every write endpoint on this page returns `501` if none is configured, because no resource here can hold a working credential without one.
- Storage credentials for an S3-compatible bucket: an access key ID, a secret access key, and the bucket name. `r2` and `custom` targets also need `--endpoint`. A `local` target needs no credentials, but it does not protect you if the server is lost.
- Know what is backed up: managed databases and app volumes. Each one references a backup target by ID, and each backup is a history row you can list, verify and restore.
- The `levelrail-cli` session signed in to your control plane (`levelrail-cli auth login`).

## Find the right page

| If you need to | Read |
| --- | --- |
| Take a first backup, set schedules, or use the backups API and CLI | [Create and schedule backups](/backups) |
| Connect a backup target or registry credential, or run the built-in registry | [Storage and volumes](/storage-and-volumes) |
| Restore a volume or database, set retention, or fix a failed backup | [Restore and retention](/restore-and-retention) |

<CardGroup cols={2}>
<Card title="Create and schedule backups" href="/backups">

First backup, schedules, incremental volume backups, API and CLI.

</Card>
<Card title="Storage and volumes" href="/storage-and-volumes">

Backup targets, connection tests, registry credentials and the built-in registry.

</Card>
<Card title="Restore and retention" href="/restore-and-retention">

Volume and database restores, retention, deleting backups and troubleshooting.

</Card>
</CardGroup>

## Rerun backups after fixing a target

When a storage key expires, update the target and then rerun what failed on it.

In the dashboard, save the new key or press **Test** on the target. If the newest backup of any database, app volume or compose database failed on that target, they are listed with a **Back them up now** button. They run one at a time, so keep the page open. Anything that could not be read is shown as not checked.

From the CLI:

```bash
levelrail-cli backup-targets recover <id> --dry-run
levelrail-cli backup-targets recover <id>
```

`recover` tests the target first and starts nothing if the test fails. It then picks every database, app volume and compose database whose newest backup went to that target and failed, and backs them up one at a time. A resource with a newer successful or running backup is left alone. Failed second destination copies are not rerun.

The command prints one result per resource and exits non-zero if any backup failed, was still running at `--timeout` (default 30 minutes each), or could not be checked.

## Move every schedule to another target

When you change storage provider, add the new target, then move the schedules in one step:

```bash
levelrail-cli backup-targets move <old> <new> --dry-run
levelrail-cli backup-targets move <old> <new> --backup-now
```

`move` tests the new target first and changes nothing if the test fails. It lists every database, app volume and compose database schedule on the old target, asks before it changes them (`--yes` skips the question), and saves each one against the new target with the same cron, retention, paused state and SQLite settings. `--backup-now` also starts a first backup for each moved schedule that is not paused.

Old backups are not copied or deleted, and the old target stays. Each schedule's retention still ages old backups out as before. A schedule whose retention would change is reported as blocked and left alone: set a retain count or days first. So is a database with point-in-time restore on and no base backup target of its own, when the new target is not plain S3. Moving from an encrypting target to one that does not encrypt is refused, even with `--yes`, unless you pass `--allow-unencrypted`.

Base backups with their own target and oplog capture are listed per database for you to change. Backup copies, control plane backups, log archive, build cache, app and bucket storage, predeploy snapshots and storage defaults are not moved. The command exits non-zero if any schedule was not moved, and it is safe to run again.

## Next steps

<CardGroup cols={2}>
<Card title="Managing databases" href="/managing-databases">

Restore, point-in-time recovery, and backup verification.

</Card>
<Card title="Object storage" href="/object-storage">

Connect Backblaze B2, Wasabi, MinIO, and other S3-compatible buckets.

</Card>
<Card title="Observability" href="/observability">

Alert rules, including `backup_missing`.

</Card>
<Card title="Deploying apps" href="/deploying-apps">

Deploy apps that use registry credentials.

</Card>
<Card title="Control plane backup" href="/control-plane-backup">

The off-box copy of the control plane and how to restore it.

</Card>
<Card title="Disaster recovery" href="/disaster-recovery">

Disaster recovery for the control plane.

</Card>
<Card title="Prove your backups work" href="/prove-your-backups-work">

Restore drills, verification and the checks that back them up.

</Card>
<Card title="Go live on your domain" href="/go-live">

Take your app live on your own domain.

</Card>
</CardGroup>
