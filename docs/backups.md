---
title: "Create and schedule backups"
sidebarTitle: "Backups"
description: "Take a first database or volume backup, set schedules, run incremental volume backups, and use the backups API and CLI."
"og:url": "https://docs.levelrail.com/backups"
---

Back up two things: the server itself (`master.key` and the control plane database) and your data (databases and app volumes). Start below, then add a schedule and test a [restore](#restore).

## First backup in 5 minutes

This path needs no bucket: a `local` target stores backups on the server itself. It proves the steps work but does not protect you if the server is lost. Finish with step 5.

<Steps>
<Step title="Back up master.key">

Every stored secret is encrypted with it, and nothing can recover it. Copy `/var/lib/levelrail-data/master.key` (or `<data dir>/master.key`) to a password manager or other storage off the server.

</Step>
<Step title="Snapshot the control plane database">

Take a snapshot of the control plane database:

   ```bash
   levelrail-cli control-plane-backups create
   levelrail-cli control-plane-backups list
   ```

</Step>
<Step title="Add a local target">

Add a local target and note its ID:

   ```bash
   levelrail-cli backup-targets create --name nightly --provider local --path nightly
   levelrail-cli backup-targets list
   ```

</Step>
<Step title="Back up a database and check the result">

If you have a database, back it up now and check the result:

   ```bash
   levelrail-cli backups trigger <database> --target <backup-target-id>
   levelrail-cli backups list <database>
   ```

   The status column reads `succeeded` when it is done. Add `--label TEXT` to `backups trigger` to name a manual backup (shown in the `LABEL` column). To run it nightly, see [Schedules](#schedules).

</Step>
<Step title="Move to an off-server target">

Before you rely on it, follow the [Quick start](#quick-start) below with a Cloudflare R2 or S3 bucket and point your schedules at that target.

</Step>
</Steps>

The control plane snapshot also sits on the server's disk. For a copy that survives losing the machine, see [Control plane backup](/control-plane-backup) and [Disaster recovery](/disaster-recovery).

## Restore

A restore overwrites live data, so both commands ask you to confirm the name.

```bash
# database: newest successful backup, wait for the result
levelrail-cli backups restore <database> --latest --confirm <database> --wait

# app volume: preview first, then run without --dry-run
levelrail-cli backups volumes list <app> <volume>
levelrail-cli app-volume-backups restore <app> <volume> --backup <id> --dry-run
levelrail-cli app-volume-backups restore <app> <volume> --backup <id> --confirm <app>/<volume>
```

For an app volume, the dry run and the dashboard restore dialog compare the backup with the current files and list what would be added, overwritten and deleted. See [Preview a volume restore](/prove-your-backups-work#preview-a-volume-restore).

The app is stopped during a volume restore and started again after it. For more options see [Restore and retention](/restore-and-retention). To restore the server itself, see [Control plane backup](/control-plane-backup#restoring).

### Restore one table

Bring back a single PostgreSQL table without touching today's data. The rows go into a new table next to the original, such as `orders_restored_20261224`. The original is never written.

In the dashboard, choose **Restore from a backup** in the database explorer (on a table, or above the list for a dropped table) or on a succeeded backup in the history. Pick the backup, pick or type the table, review the plan, then type the database name to start. It needs a root account. The same dialog lists the runs since the server last started.

From the CLI:

```bash
# show the plan, change nothing
levelrail-cli backups restore-table <database> public.orders --latest --dry-run

# run it: asks for the database name, then waits for the row count
levelrail-cli backups restore-table <database> public.orders --latest --wait
```

- The backup loads into a throwaway server first, so this needs free disk for a second copy of the database. It is refused when the disk is too small.
- The new table keeps column names, types and `NOT NULL`. It has no foreign keys, indexes, defaults, checks, triggers or grants.
- Row level security is on with no policy, so only the database's own user can read the copy.
- Compare the two tables, copy back the rows you need, then drop the new table.
- `backups table-restores <database>` lists the runs since the server last started. A restart stops a running restore. That normally leaves no new table, but look for one before you run it again. Its table comment names the restore that made it.
- A table covered by masking rules is refused, because the rules would not cover the copy. If the table no longer exists, earlier versions of the rules count too. So is a table with a column that uses a domain. Restore the backup as a new database instead.
- It needs a token or user that may write to the database, the same as an import.

## Azure Blob Storage

Create the storage account and a container first, then add the target with the account name and one of its access keys. SAS tokens are not accepted.

```bash
levelrail-cli backup-targets create --name offsite --provider azure \
  --bucket my-container --access-key-id mystorageaccount --secret-access-key "$AZURE_STORAGE_KEY"
```

`--endpoint` is optional and defaults to `https://ACCOUNT.blob.core.windows.net`. A private or local endpoint such as Azurite needs the runtime setting `backup.azure_allow_private_networks`.

Database dumps, volume archives, restores, restore tests, copies and retention work with this target. These need an S3 compatible target and are refused: point-in-time restore and base backups, MongoDB oplog capture, incremental volume backups, control plane disaster recovery, log archives, app buckets and lending the key to another target. The target is covered by tests against a mock server and Azurite, not against a live Azure account.

## Backup lifecycle at a glance

```mermaid
graph LR
    A["Create<br/>backup target"] --> B["Test<br/>connection"]
    B --> C["Define<br/>schedule"]
    C --> D["Backup runs<br/>on schedule"]
    D --> E["Retention<br/>pruning"]
    E --> F["Restore<br/>if needed"]
    D -.->|manual trigger| F
```

## Quick start

<Steps>
<Step title="Connect a backup target">

```bash
levelrail-cli backup-targets create \
  --name "primary-r2" \
  --provider r2 \
  --endpoint https://<account-id>.r2.cloudflarestorage.com \
  --bucket levelrail-backups \
  --access-key-id AKIA... \
  --secret-access-key ...
```

The response never echoes the credentials. `--provider` accepts `aws`, `r2`, or `custom`. `--endpoint` is required for `r2` and `custom`, and `aws` must omit it (AWS resolves its own endpoint per region). For Backblaze B2, Wasabi, Tigris, Google Cloud Storage, Oracle Cloud Object Storage, or MinIO, use [Object storage](/object-storage) to connect the bucket as a storage destination: the same record shows up under backup targets.

</Step>
<Step title="Test the credential">

```bash
levelrail-cli backup-targets test bkt_9f2a1c...
```

It exits non-zero with a specific message ("authentication rejected", "bucket not found") if the credential does not work, and succeeds silently if it does.

</Step>
<Step title="Schedule a database's backups against it">

```bash
levelrail-cli backups schedule set my-postgres \
  --target bkt_9f2a1c... \
  --cron "0 3 * * *" \
  --retain 7 \
  --retain-days 30
```

</Step>
<Step title="Schedule an app volume's backups against the same target">

```bash
levelrail-cli app-volume-backups schedule set my-app uploads \
  --target bkt_9f2a1c... \
  --cron "0 4 * * *" \
  --retain 14
```

</Step>
</Steps>

### Cloudflare R2 from a connected hub

With the Cloudflare hub connected, `levelrail-cli cloudflare r2 use-for-backups BUCKET --name NAME [--create-bucket]` creates the target for you: it mints an R2 token scoped to that bucket, keeps the keys in the secret store and tests the connection. See [Cloudflare R2 as a backup target](/hubs/cloudflare-r2).

## Reuse a saved storage key

A backup target can use a key that Levelrail already holds, so you do not paste it again. The target stores a reference to the saved connection, not a copy of the key.

List the keys that fit the storage provider you are setting up, then create the target with one of the refs shown:

```bash
levelrail-cli connections compatible --for backup_target --provider aws
levelrail-cli backup-targets create --name offsite --provider aws --bucket my-bucket \
  --use-connection cloudaccount:<account-id>
```

Both calls need a token with `write:sensitive`. The dashboard backup target form offers the same list under **Saved key**.

`--use-connection` works with `--provider aws`, `r2` and `custom`, and cannot be combined with key flags. What can lend a key:

| Saved connection | Conditions |
| --- | --- |
| AWS or Scaleway cloud account, or node provider connection | A long lived access key (not a role or a short lived session). The account is not disabled and not limited to one app or organization. The target points at that provider's own storage endpoint over https. For Scaleway, use `--provider custom` with its endpoint and region. |
| Another backup target | The same endpoint, and it holds its own key. A target that borrows a key cannot lend it on. |

For R2, only a saved R2 backup target can lend its key. To create a key from a connected Cloudflare account instead, see [Cloudflare R2 from a connected hub](#cloudflare-r2-from-a-connected-hub).

A target with a borrowed key cannot be attached to an app as its storage, and cannot take incremental backups of a volume on another node. Give the target its own key for those.

### Switch an existing target to a saved key

An existing target can switch to a saved key without being recreated. Its own stored key is dropped, so the saved key is the only one it uses.

```bash
levelrail-cli backup-targets update <id> --name offsite --provider aws --bucket my-bucket \
  --use-connection cloudaccount:<account-id>
```

- `--use-connection` works with `aws`, `r2` and `custom` only, and cannot be combined with `--access-key-id`, `--secret-access-key`, `--private-key-file`, `--private-key-passphrase` or `--clear-ca-bundle`.
- The same lending rules as above apply. A target whose key other targets borrow is refused with `409`, and the error names those targets. Give them their own keys first.
- A target that an app uses as its storage, or that holds a storage bucket, is also refused with `409`, because those need the target's own key. Detach the app and remove the bucket first.
- The change is all or nothing: if it fails, the target keeps its own key and its old settings.
- The command prints a warning when the saved key is a full account key.
- The API is `PUT /api/v1/backup-targets/{id}` with `use_connection` in the body. It needs a token with `write:sensitive`.
- In the dashboard, choose **Use saved key** on the backup target's row and pick one of the keys that fit. The button is shown for `aws`, `r2` and `custom` targets whose endpoint belongs to a known storage provider.

### Full account keys

An AWS or Scaleway account key reaches every bucket in the account, not only the one you name. `connections compatible` shows `full_account_key` under `WARNINGS`, and creating the target prints a warning. To limit what a target can reach, create a key scoped to one bucket at the provider and pass it with `--access-key-id` and `--secret-access-key`. A key borrowed from another backup target reaches whatever that key reaches.

### When you remove the lending connection

| You remove | What happens |
| --- | --- |
| A backup target whose key another target uses | Refused with `409`. Give the other targets their own keys, or remove them, first. |
| A cloud account | Refused with `409` while targets use its key. The dashboard or `DELETE /api/v1/cloud-accounts/{id}?force=true` can delete it anyway. |
| A node provider connection | Refused with `409` while targets use its key. `levelrail-cli nodes providers disconnect --provider NAME --force` disconnects anyway. |

If you force it, the targets that depended on that key stop working: their backups and restores fail until you give each one its own key. Run `levelrail-cli backup-targets update <id>` with `--name`, `--provider`, `--bucket`, `--access-key-id` and `--secret-access-key` (plus `--endpoint` and `--region` if the target has them). Objects already in the bucket are not deleted.

## Where your copies live

The Backups page draws, for each database and volume, the server holding the data and every destination of its newest backup.

- **Off site** is shown only for AWS S3 and Cloudflare R2 targets.
- A local target is on the control plane's disk: **Same server** when the data is there too, otherwise **Another server**.
- Custom S3, SFTP and network share targets show **Location unknown**, because they can be on the same machine or rack.
- **Only on this server** marks a single backup copy that shares a disk host with the data. **Only one copy** marks a single copy elsewhere.

Server region and zone come from the node's settings. Set them under Nodes to see them here.

The coverage list can be searched when it is long, and **Not protected (n)** shows only the resources with no backup schedule.

## Copy on a removable drive

Keep an offline copy on a USB drive. Mount the drive on the server yourself, then run this on that server:

```
sudo mount -o nodev,nosuid,noexec /dev/sdX1 /mnt/backupdrive
levelrail-cli backups drive init /mnt/backupdrive
levelrail-cli backups drive status
```

`init` writes a marker file on the drive, saves the folder and approves that drive. While an approved drive is mounted there, each finished encrypted backup is copied, read back and checked, and a notification says when the drive can be removed. Unmount it before you unplug it. Levelrail never formats or mounts the drive. It deletes only its own unfinished `.partial` files, so make room or swap drives yourself when it is full.

- The drive is treated as untrusted. Always mount it with `nodev,nosuid,noexec`.
- Without the marker, or when the folder is not a separately mounted drive, nothing is written. Pass `--data-dir` if the server's data folder is not `/var/lib/levelrail-data`.
- A drive that was not approved with `init` gets nothing, even with a marker.
- On Linux the folder must be a mount point whose source differs from the one holding the system and the server's data. `init` prints that source: check it.
- btrfs subvolumes of the system disk share its source and are refused. ZFS datasets have their own names, so a dataset on the same pool is accepted although it is not a separate disk: do not use one.
- In a container, a bind mount of a folder on the data disk is refused. Mount the drive on the host first. The container cannot see past its own mounts, so check the printed source.
- Unencrypted backups are left out unless `offline_drive.allow_unencrypted` is on. Keep the backup key somewhere other than the drive.
- A backup that keeps failing is retried with a growing wait, and you get one notification. A file too large for the file system (FAT32 stops at 4 GB) is not tried again on that drive.
- Incremental volume snapshots, point-in-time (WAL) files and control plane backups are not copied.
- In a container, pass the drive in with `-v /mnt/backupdrive:/mnt/backupdrive:rslave`.

The `offline_drive.*` [runtime settings](/runtime-settings#data-retention) set the approved drives, check interval, how old a backup may be to be copied, the free space to keep, retry waits, the reminder after the drive was not seen, and the shortest time between notifications.

## Database and app volume backups

A backup target does not know what it is backing up: databases and app volumes reference the same `target_id`.

| Resource | Trigger | History | Schedule |
| --- | --- | --- | --- |
| Database | `POST /api/v1/databases/{name}/backups` | `GET /api/v1/databases/{name}/backups` | `PUT`/`DELETE /api/v1/databases/{name}/backup-schedule` |
| App volume | `POST /api/v1/apps/{name}/volumes/{volume}/backups` | `GET /api/v1/apps/{name}/volumes/{volume}/backups` | `PUT`/`DELETE /api/v1/apps/{name}/volumes/{volume}/backup-schedule` |

Both trigger endpoints validate `target_id` against a real backup target, create a backup history record, start the dump-and-upload (or volume-tar-and-upload) in the background, and return `202 Accepted` immediately. Poll the history endpoint to see the result: status starts at `running`.

A database dump and a volume archive both stream from their source to the bucket and never touch local disk. The one local write is the backup's own history row, in the control plane's SQLite database under `APP_DATA_DIR`. Before starting, the control plane checks free space there and fails fast with `507` instead of failing confusingly partway through. The floor is `APP_MIN_BACKUP_DISK_MB` (default `256`); an unconfigured or unreadable data directory skips the check. If space runs out after a request was accepted, the backup or restore is recorded as failed with the reason.

App volume backups (manual and scheduled), restores and restore-as-new run on the node the app is on, through that node's agent. If the node is not connected, the agent is too old, or the volume is not on that node, the run is recorded as failed with the reason. It never falls back to the control plane's own Docker.

A scheduled database backup that falls due while an import or restore of that database is running is not skipped: it runs once, after the import or restore ends. The same applies to a scheduled volume backup while a restore of that volume or an import of its app is running. A restore that was cut off and waits for a decision is different: the run is recorded as failed with that reason.

### Cancel a run

A running backup, restore or restore drill has a cancel button in its history row. From the CLI, pass the run's ID:

```bash
levelrail-cli backups cancel <run-id>
```

| Run | What happens |
| --- | --- |
| Backup | The unfinished copy is not kept. A paused app is resumed and its post-backup command still runs. |
| In-place restore | Works until the restore starts to replace data. After that the request is refused with `409` and the restore runs to the end. |
| Restore drill | The scratch copy is deleted. The backup and the live data are not touched. |

The row reads `canceled` once everything is put back, and its error says who canceled it. If the app could not be resumed or its post-backup command failed, the row reads `failed` instead, with the reason. A canceled run is not counted as a failure in backup health or alerts.

### Schedules

Database schedules are stored on the database itself. App volume schedules are stored per named volume, because a service can declare several named volumes in `app.yaml` and there is no single "app" to attach one schedule to. Both use the same cron validation (a bad cron string returns `400` at request time), the same retention fields, and the same check that the target exists before saving.

On the dashboard, a database's schedule form is on its Overview page and an app volume's is on the app's Volumes tab. Backup targets themselves are configured account-wide under **Settings, Backup targets**.

A backup schedule that stays paused for more than 3 days shows up as a needs attention item. Change the number of days with the `schedules.paused_backup_days` [runtime setting](/runtime-settings-deploys).

### Schedule time zone

A schedule is read in UTC unless you give it an IANA time zone such as `Europe/Berlin`. This applies to database, app volume and compose database schedules. Set it in the schedule form, or with `--timezone`:

```bash
levelrail-cli app-volume-backups schedule set <app> <volume> --target ID --cron "0 2 * * *" --timezone Europe/Berlin
levelrail-cli apps backups schedule set <app> <service> --target ID --cron "0 2 * * *" --timezone Europe/Berlin
```

In the CLI, leaving `--timezone` out keeps the saved zone, and `--timezone ""` goes back to UTC.

### Stopped databases

A scheduled backup of a stopped database is skipped, not failed: no history row is written and nothing alerts. The database reports `backup_skipped_at` and `backup_skip_reason` (`levelrail-cli databases get <name>` prints them), and the schedule runs again once the database is started. A manual backup of a stopped database is refused with `409`.

### Pause a schedule

`levelrail-cli backups schedule pause <database>` (and `app-volume-backups schedule pause <app> <volume>`) stops the scheduler from running a schedule while keeping its cron, target and retention. `resume` turns it back on. A manual backup still works while paused, and the missing-backup alert stays quiet for a paused schedule. The API is `POST .../backup-schedule/pause` and `.../resume`, and the schedule resource reports `paused`. Compose database services have no pause yet.

### Late backups

A scheduled database or app volume backup that has not succeeded when its schedule expects it shows in the attention list. Paused schedules and stopped apps are left out. `APP_ATTENTION_BACKUP_GRACE` sets how late counts. To run all late backups at once, use the [`backups.overdue.run` fix](/fix-it).

### Scheduled target checks

Every backup target is checked on an interval (default 24h, set it with `backup.target_probe_interval`, `0` turns it off), and a failing target shows in the attention list. The check signs in and reads only. It writes nothing, so a missing write or delete permission is not found by it. **Test connection** on the target does write, read and delete a small object on every kind except S3, and a failure it records on those kinds stays until a later test passes.

### Move schedules to another target

When deleting a backup target, **Move schedules** first repoints its database, app volume and compose backup schedules to another target. The destination is tested, and the dialog lists what moves and what stays. Existing backup copies are not copied or moved, and settings such as log archive, storage defaults or control plane backups keep using the old target until you change them. A point-in-time database without its own base backup schedule also stays.

The API is `POST /api/v1/backup-targets/{id}/move` (root): send `{"to": "<target id>", "dry_run": true}`, then repeat with `dry_run` false and the returned `plan_hash`. A `409` means the schedules changed, so review again.

### Smaller than usual

A database backup much smaller than the earlier ones is marked with a percentage. Check that the data is still there before older backups are removed.

The restore drill history has an **Export CSV** button.

### Coverage days and restore estimate

Both are beta and have not been tested on a live server.

A database's Overview page shows the last 30 days of backups, one mark per day, so a day without a successful backup is easy to spot. From the CLI, `levelrail-cli databases backup-days <database>` lists succeeded, failed and running backups per day. It takes `--days` (up to 366) and `--timezone`.

The restore dialog and `levelrail-cli databases restore-estimate <database>` show how long a restore is likely to take. The figure is the median of past successful restores of that database, so it reads `unknown` until one has succeeded.

### Empty volume backups

A volume backup that held no files is marked **Empty, no files**, and there is nothing to restore from it. Restore an older backup instead.

### Volume backup commands

App volume backups have the same lifecycle as database backups:

```bash
levelrail-cli app-volume-backups trigger <app> <volume> --target ID
levelrail-cli app-volume-backups list <app> <volume>
levelrail-cli app-volume-backups verify <app> <volume> --backup ID
levelrail-cli app-volume-backups restore <app> <volume> --backup ID --confirm APP/VOLUME
levelrail-cli app-volume-backups restore-as-new <app> <volume> --backup ID
levelrail-cli app-volume-backups restore-as-new <app> <volume> --backup ID --switch   # add --yes --app-yaml-checked to skip the prompts
```

`--switch` (on the dashboard, **Use restored data** after a restore into a new volume) mounts the restored volume at the same path, restarts the app and waits until it runs on it. If the app does not start, the old volume and its backup schedule are put back. The old volume is kept so you can go back. Its backup schedule is copied to the new volume and paused on the old one; retention buckets and hooks are not copied. If the schedule was already paused, the copy is paused too and you are told how to resume it. When the server cannot show what the containers mount, you get a warning to check by hand. An app with saved changes that are not applied yet is refused until you apply them. A later deploy of an `app.yaml` that declares the old volume mounts it again and leaves its schedule paused, so rename it there first; you confirm this before the switch. Stopped apps, apps that run to completion (`restart: "no"` or `on-failure`), services of a compose or managed stack, per-node services and apps with replicas on other servers are refused.

### Compression, encryption and consistency

New app volume backups are streamed as tar, compressed with zstd and encrypted with age on the control plane before upload, so the bucket only ever holds ciphertext. Each backup records its encoding, so backups from before this feature stay restorable. The key, retention buckets, consistency hooks and size and time budgets are covered in [Prove your backups work](/prove-your-backups-work).

Database dumps are not re-encoded: they stream straight from the dump command as before.

### Incremental volume backups

Turn this on per backup target and new volume backups become encrypted, deduplicated [restic](https://restic.net) snapshots: only data that changed since the last run is uploaded. It is off by default, and existing archives stay restorable.

```bash
levelrail-cli backup-targets create --name offsite --provider aws --bucket my-bucket \
  --access-key-id ID --secret-access-key KEY --incremental-volumes
levelrail-cli backup-targets incremental <target-id> [--off] [--json]
```

In the dashboard, use **Turn on incremental** under **Settings, Backup targets**. The API is `PUT /api/v1/backup-targets/{id}/incremental-volumes` with `{"enabled": true}`.

How it runs: restic starts as a short-lived container on the app's node, only while a backup, restore or delete runs. The image is pinned by digest; `backup.restic_image` (seeded by `APP_BACKUP_RESTIC_IMAGE`) points at a mirror. The repository is `<bucket or directory>/restic-volumes`. Restores read a tar stream from the snapshot and go through the same safety copy and checks as archives.

- Works with S3 compatible targets, local directories and SFTP with a private key without a passphrase. WebDAV, node endpoints, SFTP password sign in and SQLite volumes keep full archives, as does a local directory target for an app on another node.
- The repository password is generated once and stored as an encrypted secret. It is also written to the [control plane escrow bundle](/disaster-recovery) as `restic-keys.json`. Write a new bundle after turning this on.
- Deleting a backup (or retention) runs `restic forget --prune` for that snapshot.
- The size shown for a backup is the volume size restic processed, not the space it added.
- Backup copies to a second target do not include incremental backups yet.

## New volumes are protected automatically

`backup.auto_protect_volumes` is on by default. A volume attached from now on, by any path, gets a daily backup (kept 7 daily, 4 weekly, 6 monthly) as soon as a backup target exists. The target is `backup.auto_protect_target` when set, otherwise the oldest off disk target, otherwise a local one (which is not a backup).

- Volumes that were already attached before the upgrade are not changed. Use **Protect all** on the Backups page.
- Shares, canary and temporary environments are skipped.
- Clear a volume's schedule to opt it out. It is not scheduled again.
- A run missed while the server was down starts on the next pass.

## Take the first backup right after Protect all

**Protect all** adds schedules, so the first backup would otherwise wait for the next scheduled time. When the dialog reports what it scheduled, choose **Back up now** to start those backups, and **Retry failed** for any that did not start. In the CLI, add `--run-now`:

```bash
levelrail-cli backups protect --run-now
```

Incremental repositories are pruned once a week and one slice of their data is read back, so everything is read after `backup.repo_check_subsets` checks. A failed check shows on the Backups page and in `backups coverage` (`repository_problems`). See [Runtime settings](/runtime-settings#data-retention) for the knobs.

Restore drills of SQLite files also run `PRAGMA integrity_check`.

Restore drills do not run on local or node directory targets. The Backups page shows one next step instead, **Add off-server target**. After adding one, point those backups at it.

## Project recovery drill

A recovery drill answers whether a whole project would come back from its backups. It runs one item after another: an app with a linked PostgreSQL database is booted against its newest backup on a sealed network, and other databases and volumes get a normal restore drill. The live project is not touched.

Each item ends as proven, failed or not proven. Not proven items say why, for example no backup, no health check, a local backup target or another server. In the plan, an app item names its linked database when you may see it, so the suggested fix is a command you can run. Apps are not started together, so calls between apps are not tested. DNS, certificates and external services are not part of a drill.

```
levelrail-cli projects drill shop --plan
levelrail-cli projects drill shop --wait
levelrail-cli projects drills shop --markdown
levelrail-cli projects drill-schedule shop --every 7d
```

With `--wait` the command exits 0 only when the drill passed. A number that was not measured prints as "not known yet".

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/projects/{id}/drills/plan` | `read` |
| `POST` | `/api/v1/projects/{id}/drills` | `write:sensitive` |
| `GET` | `/api/v1/projects/{id}/drills` | `read` |
| `GET` | `/api/v1/projects/{id}/drills/{drillId}` | `read` |
| `POST` | `/api/v1/projects/{id}/drills/{drillId}/cancel` | `write:sensitive` |
| `GET` | `/api/v1/projects/{id}/drill-schedule` | `read` |
| `PUT` | `/api/v1/projects/{id}/drill-schedule` | `write:sensitive` |

Starting a drill needs the rights of every item: booting an app also needs `root` on the app and its database. Agent tokens cannot start one. A schedule (`{"every": "7d"}`, off by default) runs with the access of the person who saved it and turns itself off when they lose it. One drill runs at a time on the server.

## API reference

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/backup-targets` | `read` |
| `POST` | `/api/v1/backup-targets` | `write:sensitive` |
| `GET` | `/api/v1/backup-targets/{id}` | `read` |
| `PUT` | `/api/v1/backup-targets/{id}` | `write:sensitive` |
| `DELETE` | `/api/v1/backup-targets/{id}` | `write:sensitive` |
| `POST` | `/api/v1/backup-targets/sftp-host-key` | `write:sensitive` |
| `POST` | `/api/v1/backup-targets/{id}/test` | `write:sensitive` |
| `POST` | `/api/v1/backup-targets/{id}/drill` | `write:sensitive` |
| `GET` | `/api/v1/registry-credentials` | `read` |
| `POST` | `/api/v1/registry-credentials` | `write:sensitive` |
| `GET` | `/api/v1/registry-credentials/{id}` | `read` |
| `PUT` | `/api/v1/registry-credentials/{id}` | `write:sensitive` |
| `DELETE` | `/api/v1/registry-credentials/{id}` | `write:sensitive` |
| `POST` | `/api/v1/registry-credentials/{id}/test` | `write:sensitive` |
| `GET` | `/api/v1/registry-credentials/{id}/repositories` | `read:sensitive` |
| `GET` | `/api/v1/registry-credentials/{id}/tags?repository=...` | `read:sensitive` |
| `GET` | `/api/v1/settings/registry` | `read` |
| `PUT` | `/api/v1/settings/registry` | `root` |
| `DELETE` | `/api/v1/settings/registry` | `root` |
| `GET` | `/api/v1/registry/repositories` | `read` |
| `GET` | `/api/v1/registry/tags?repository=...` | `read` |
| `GET` | `/api/v1/backups?limit=&before=` | `read` |
| `POST` | `/api/v1/databases/{name}/backups` | `write:sensitive` |
| `GET` | `/api/v1/databases/{name}/backups?limit=&before=` | `read` |
| `DELETE` | `/api/v1/databases/{name}/backups/{historyId}` | `write:sensitive` |
| `PUT` | `/api/v1/databases/{name}/backup-schedule` | `write:sensitive` |
| `DELETE` | `/api/v1/databases/{name}/backup-schedule` | `write:sensitive` |
| `GET` | `/api/v1/databases/{name}/backup-days` | `read` |
| `GET` | `/api/v1/databases/{name}/restore-estimate` | `read` |
| `GET` | `/api/v1/backups/health` | `read` |
| `GET` | `/api/v1/backups/coverage` | `read` |
| `POST` | `/api/v1/backups/protect-all` | `write:sensitive` |
| `POST` | `/api/v1/backups/encryption-key/ack` | `write:sensitive` |
| `GET` | `/api/v1/storage/orphans` | `read` |
| `DELETE` | `/api/v1/storage/orphans/{id}` | `write:sensitive` |
| `GET` | `/api/v1/backups/drills?service=&volume=&database=&limit=` | `read` |
| `GET` | `/api/v1/backups/drills/{id}` | `read` |
| `POST` | `/api/v1/backups/drills` | `write:sensitive` |
| `POST` | `/api/v1/backups/runs/{id}/cancel` | `write:sensitive` |
| `POST` | `/api/v1/backups/drills/{id}/cancel` | `write:sensitive` |
| `POST` | `/api/v1/backups/restores/{id}/cancel` | `root` |
| `POST` | `/api/v1/backups/protection/refresh` | `write:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backup-policy` | `read` |
| `PUT` | `/api/v1/apps/{name}/volumes/{volume}/backup-policy` | `write:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backup-policy/exclude-check?path=&path=` | `read:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/restore-preview` | `read:sensitive` |
| `POST` | `/api/v1/apps/{name}/volumes/{volume}/restore-to` | `write:sensitive` |
| `POST` | `/api/v1/apps/{name}/volumes/{volume}/backups` | `write:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backups?limit=&before=` | `read` |
| `DELETE` | `/api/v1/apps/{name}/volumes/{volume}/backups/{historyId}` | `write:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backup-schedule` | `read` |
| `PUT` | `/api/v1/apps/{name}/volumes/{volume}/backup-schedule` | `write:sensitive` |
| `DELETE` | `/api/v1/apps/{name}/volumes/{volume}/backup-schedule` | `write:sensitive` |

## CLI

```bash
levelrail-cli backup-targets list
levelrail-cli backup-targets get <id>
levelrail-cli backup-targets delete <id>
levelrail-cli backup-targets test <id>
levelrail-cli backup-targets create --name NAME --provider PROVIDER --bucket BUCKET --access-key-id ID --secret-access-key KEY [--endpoint URL] [--region REGION]
levelrail-cli backup-targets create --name NAME --provider PROVIDER --bucket BUCKET --use-connection REF
levelrail-cli connections compatible --for backup_target --provider PROVIDER
# --endpoint is required for r2 and custom, --region is also required for custom.
levelrail-cli backup-targets update <id> --name NAME --provider PROVIDER --bucket BUCKET [--access-key-id ID --secret-access-key KEY] [--endpoint URL] [--region REGION]
# delete returns 409 listing live users of the target. History of deleted resources is kept (shown as target deleted) but cannot be restored from the console; recreating a target does not reattach it. Bucket objects stay in the bucket.

levelrail-cli registry-credentials list
levelrail-cli registry-credentials get <id>
levelrail-cli registry-credentials delete <id>
levelrail-cli registry-credentials test <id>
levelrail-cli registry-credentials create --name NAME --registry-host HOST --username USER --password PASS [--expires-at RFC3339]
levelrail-cli registry-credentials update <id> --name NAME --registry-host HOST --username USER [--password PASS] [--expires-at RFC3339]
levelrail-cli registry-credentials repositories <id>
levelrail-cli registry-credentials tags <id> <repository>

levelrail-cli registry status
levelrail-cli registry enable --host HOST
levelrail-cli registry disable
levelrail-cli registry repositories
levelrail-cli registry tags --repository NAME

levelrail-cli backups schedule set <database> --target ID --cron EXPR [--retain N] [--retain-days N]
levelrail-cli backups schedule clear <database>
levelrail-cli backups schedule pause|resume <database>
levelrail-cli backups cancel <run-id>
levelrail-cli backups delete <database> <backup-id>
levelrail-cli backups list-all [--limit N] [--before RFC3339]
levelrail-cli backups health
levelrail-cli backups protection [--refresh]
levelrail-cli backups drill run --backup ID
levelrail-cli backups drill list [--app A --volume V | --database D]
levelrail-cli backups drill show <drill-id>
levelrail-cli backups volumes list <app> <volume>
levelrail-cli backups volumes policy get|set <app> <volume> [--retain-daily N --retain-weekly N --retain-monthly N --pre-hook CMD --post-hook CMD --pause --exclude PATH ... --clear-excludes --dry-run]
levelrail-cli backups volumes restore <app> <volume> --backup ID [--target-app APP] [--node NODE] [--new-volume NAME]

levelrail-cli app-volume-backups schedule set <app> <volume> --target ID --cron EXPR [--retain N] [--retain-days N]
levelrail-cli app-volume-backups schedule clear <app> <volume>
levelrail-cli app-volume-backups delete <app> <volume> <backup-id>
```

## Backups that all start at the same time

Scheduled backups run one after another, so many backups set to the same minute start later than their page says, and they compete with jobs, restarts and redeploys. The **Schedules** page and `levelrail-cli schedules spread` can give each one its own time. See [spread work that starts together](/scheduled-jobs#spread-work-that-starts-together). A backup is never moved so far later that the gap would trip the missing backup warning, and its retention rules stay as they are.

## Next steps

- [Restore and retention](/restore-and-retention): keep the right copies and drill restores.
- [Control plane backup](/control-plane-backup): protect the server itself.
- [Disaster recovery](/disaster-recovery): rebuild on a new machine.
