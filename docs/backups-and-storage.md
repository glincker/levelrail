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

## Why a backup target is its own resource

A backup target is a separate resource, not a field on a database or volume. Any number of databases and app volumes reference it by ID. You connect a bucket once in **Settings, Backup targets**, every backup schedule references it by `target_id`, and rotating a leaked access key happens in one place.

### Credentials are write-only

- Credentials never round-trip through the API: `access_key_id` and `secret_access_key` are accepted only in create and update request bodies.
- They are written to the secrets store before the backup target record is saved, so a failed save never orphans a credential.
- `GET` and `PUT` responses never echo credential fields, and error responses never include them.

Registry credentials follow the same pattern: only `password` is accepted, it goes to the secrets store first, and it is never echoed back. When you reference a registry credential in `app.yaml` by name, the deploy authenticates without the password being stored in the file.

Every write endpoint on this page returns `501` if the control plane has no master key configured, because none of these resources can hold a working credential without one.

## Test a connection before it is needed

Both resources expose a `POST .../test` endpoint that validates the credential without doing the real operation.

<img src="/assets/screenshots/backups-light.png" alt="Levelrail Backups page on a fresh install, prompting you to add a backup target" className="block dark:hidden" />
<img src="/assets/screenshots/backups.png" alt="Levelrail Backups page on a fresh install, prompting you to add a backup target" className="hidden dark:block" />

<Tabs>
<Tab title="Backup target">

`POST /api/v1/backup-targets/{id}/test` calls `HeadBucket` against the bucket. Nothing is uploaded or deleted.

- `401` or `403`: authentication rejected. Check the access key ID and secret access key.
- `404`: bucket not found. Check the bucket name, region, and endpoint.
- Anything else: the backup target could not be reached.

CLI: `levelrail-cli backup-targets test <id>`. Dashboard: the **Test connection** button on each row of the Backup targets table.

`HeadBucket` does not prove the key can write or delete, which backups and pruning need. A storage destination's connection test (`levelrail-cli storage test <id>`) does a full write, read, and delete round trip, see [Object storage](/object-storage#what-the-connection-test-does).

</Tab>
<Tab title="Registry credential">

`POST /api/v1/registry-credentials/{id}/test` authenticates the stored username and password against the registry host the same way a real image pull does. No image is pulled.

- Unauthorized response: authentication rejected by the registry. Check the username and password.
- Anything else: the registry could not be reached.

CLI: `levelrail-cli registry-credentials test <id>`. Dashboard: the **Test connection** button on each row of the Registry credentials table.

</Tab>
</Tabs>

### Run a write and restore drill on a backup target

`POST /api/v1/backup-targets/{id}/drill` (ability `write:sensitive`) uploads a random 256 byte sample under the `.drill/` prefix, downloads it, compares the bytes and deletes it. A pass proves the key can write, read back and delete. Because it can delete, the result carries `delete_allowed: true` and a `warning` that a leaked key could erase backups; the CLI prints it as `warning: ...`. Use object lock or a policy that denies delete to harden the target.

```bash
levelrail-cli backup-targets drill bkt_9f2a1c...
# backup target "bkt_9f2a1c...": wrote and restored a 256 byte sample (upload 84 ms, download 41 ms), cleaned up: true
```

It takes the target id and the usual API flags (`--token`, `--api-url`, `--profile`, `--json`, `--output`, `--query`). The response has `ok`, `stage`, `bytes`, `upload_ms`, `download_ms`, `cleaned_up`, `checksum_ok` and `error`.

- A storage refusal answers `200` with `ok: false`; `stage` is `upload`, `download` or `compare` and `error` holds the reason. The CLI prints `drill failed at <stage>: <error>` and exits with the check-failed code.
- `404`: no such backup target. `501`: no master key is configured, or this target type cannot run the drill. `502`: the target could not be reached.

## Database and app volume backups

A backup target does not know what it is backing up: databases and app volumes reference the same `target_id`.

| Resource | Trigger | History | Schedule |
| --- | --- | --- | --- |
| Database | `POST /api/v1/databases/{name}/backups` | `GET /api/v1/databases/{name}/backups` | `PUT`/`DELETE /api/v1/databases/{name}/backup-schedule` |
| App volume | `POST /api/v1/apps/{name}/volumes/{volume}/backups` | `GET /api/v1/apps/{name}/volumes/{volume}/backups` | `PUT`/`DELETE /api/v1/apps/{name}/volumes/{volume}/backup-schedule` |

Both trigger endpoints validate `target_id` against a real backup target, create a backup history record, start the dump-and-upload (or volume-tar-and-upload) in the background, and return `202 Accepted` immediately. Poll the history endpoint to see the result: status starts at `running`.

A database dump and a volume archive both stream from their source to the bucket and never touch local disk. The one local write is the backup's own history row, in the control plane's SQLite database under `APP_DATA_DIR`. Before starting, the control plane checks free space there and fails fast with `507` instead of failing confusingly partway through. The floor is `APP_MIN_BACKUP_DISK_MB` (default `256`); an unconfigured or unreadable data directory skips the check. If space runs out after a request was accepted, the backup or restore is recorded as failed with the reason.

App volume backups (manual and scheduled), restores and restore-as-new run on the node the app is on, through that node's agent. If the node is not connected, the agent is too old, or the volume is not on that node, the run is recorded as failed with the reason. It never falls back to the control plane's own Docker.

### Schedules

Database schedules are stored on the database itself. App volume schedules are stored per named volume, because a service can declare several named volumes in `app.yaml` and there is no single "app" to attach one schedule to. Both use the same cron validation (a bad cron string returns `400` at request time), the same retention fields, and the same check that the target exists before saving.

On the dashboard, a database's schedule form is on its Overview page and an app volume's is on the app's Volumes tab. Backup targets themselves are configured account-wide under **Settings, Backup targets**.

### Stopped databases

A scheduled backup of a stopped database is skipped, not failed: no history row is written and nothing alerts. The database reports `backup_skipped_at` and `backup_skip_reason` (`levelrail-cli databases get <name>` prints them), and the schedule runs again once the database is started. A manual backup of a stopped database is refused with `409`.

### Pause a schedule

`levelrail-cli backups schedule pause <database>` (and `app-volume-backups schedule pause <app> <volume>`) stops the scheduler from running a schedule while keeping its cron, target and retention. `resume` turns it back on. A manual backup still works while paused, and the missing-backup alert stays quiet for a paused schedule. The API is `POST .../backup-schedule/pause` and `.../resume`, and the schedule resource reports `paused`. Compose database services have no pause yet.

### Volume backup commands

App volume backups have the same lifecycle as database backups:

```bash
levelrail-cli app-volume-backups trigger <app> <volume> --target ID
levelrail-cli app-volume-backups list <app> <volume>
levelrail-cli app-volume-backups verify <app> <volume> --backup ID
levelrail-cli app-volume-backups restore <app> <volume> --backup ID --confirm APP/VOLUME
levelrail-cli app-volume-backups restore-as-new <app> <volume> --backup ID
```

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

### What a volume restore does

An in-place restore stops the app, copies the volume's current files to a scratch volume on the same server, extracts the backup, then compares the file count and total size with the backup before starting the app again. If the extract or the check fails, the previous files are put back and the restore is recorded as failed. An app that was already stopped stays stopped. Only one volume restore runs per app at a time.

A backup that does not read as a tar archive is refused before anything is deleted. A SQLite backup (a volume with `sqlite_path` set) is a single database file: restoring it replaces the file at `sqlite_path` and removes its `-wal`, `-shm` and `-journal` files, leaving the rest of the volume as it is. If the volume no longer has a `sqlite_path`, the restore is refused.

The safety copy needs free disk space the size of the volume. If it cannot be made, nothing is changed. The `volumes.restore_skip_safety_copy` setting turns it off:

```
levelrail-cli settings runtime set volumes.restore_skip_safety_copy true
```

### Restore to a new volume, app or node

`POST /api/v1/apps/{name}/volumes/{volume}/restore-to` restores a volume backup into a new volume and never writes to an existing one. It takes an optional `target_app` (names the volume for that app so deploying it mounts the data), an optional `node_id`, and an optional `new_volume_name`. On the CLI:

```bash
levelrail-cli backups volumes restore <app> <volume> --backup ID [--target-app APP] [--node NODE] [--new-volume NAME]
```

### Instance-wide backup visibility

`GET /api/v1/backups` (newest first, cursor-paginated with `?limit=&before=`) lists backups across every database and app volume. Each entry carries `resource_kind` (`database` or `volume`) and identity fields (`database_name`, or `service_name` and `volume_name`).

On the CLI the attempt history is `levelrail-cli backups list-all [--limit N] [--before RFC3339]` and the health view is `levelrail-cli backups health`.

To see everything stored on one destination, including history of apps that no longer exist, use `levelrail-cli backups list-all --target <destination-id>`. `levelrail-cli storage delete` refuses while any history references the destination and names this command in its error. Remote objects are never removed by a destination delete; they stay in the bucket.

### Coverage: what is and is not protected

The top-level **Backups** page leads with coverage, not history. It answers "is everything backed up, and has a restore been proven?" at a glance:

- A summary: how many resources are protected, the last verified restore, the next run and the storage used.
- One row for every database and every app volume, protected or not, each with a state and one primary action.
- A compact card for encryption and bucket safety, a small timeline of restore drills, an **Orphaned data** panel, and a collapsed **Recent activity** section holding the attempt history.

Each resource is in exactly one state:

| State | Meaning | Primary action |
| --- | --- | --- |
| Protected and verified | Scheduled, has a backup, and a restore drill passed | Restore |
| Protected, not verified | Scheduled and backed up, but no restore has been proven | Restore (and Prove restore) |
| Scheduled, never ran | A schedule exists but no backup has completed | Back up now |
| Backups failing | Every attempt failed, or the last drill failed | Back up now |
| Not protected | No schedule or no target. A backup taken by hand does not count | Protect |

A resource counts as protected only when it is scheduled and has a successful backup. [Preview environments](/previews) and canaries are marked **Scratch** and left out of the totals.

**Protect everything** (`POST /api/v1/backups/protect-all`) schedules every unprotected resource in one step. You pick a destination (or connect one inline from a provider preset: Cloudflare R2, Backblaze B2, Wasabi, AWS S3, MinIO, or local disk), a schedule, and how many backups to keep. The dialog previews the plan first, and nothing changes until you apply. Scratch resources are off unless you opt in. The same flow on the CLI:

```bash
levelrail-cli backups coverage [--unprotected]
levelrail-cli backups protect-all --target ID                       # prints the plan, changes nothing
levelrail-cli backups protect-all --target ID --apply [--schedule "0 3 * * *"] [--retain 7] [--retain-days 30]
```

The default schedule and retention come from `APP_BACKUP_DEFAULT_SCHEDULE` (default `0 3 * * *`), `APP_BACKUP_DEFAULT_RETAIN` (default 7) and `APP_BACKUP_DEFAULT_RETAIN_DAYS` (default 30). They are suggestions: a database without a schedule shows them on its own Backups card once a destination exists, and applies them only when you click. The dashboard also shows a recommendation when resources are not backed up.

### Fix what is not ready

**Fix what is not ready** in the readiness section previews, then applies, a schedule for each unscheduled resource and one restore drill where a restore is unproven. Everything else, including a target that is not off this server, is listed as a gap. Applying needs the deploy ability, and each item runs with your own access and reports its own result.

```bash
levelrail-cli backups protect --dry-run              # prints the plan and the gaps
levelrail-cli backups protect [--target ID]          # applies it, exits non-zero if an item was refused or failed
```

### Local directory target

For a single box, or to try backups before you have a bucket, add a `local` target. Backups, retention pruning, listing and restore verification work as with S3.

```bash
levelrail-cli backup-targets create --name nightly --provider local --path nightly
```

The directory lives under `APP_BACKUP_LOCAL_ROOT` (default `backups/` under `APP_DATA_DIR`, which must be an absolute path; otherwise local targets are refused until one is set). The path must be relative and cannot leave the root, symlinks included. Directories are created with mode `0700`. Each write checks free space against `APP_MIN_BACKUP_DISK_MB` (default `256`) and refuses with an error when the disk is below it.

<Warning>
**One-line setup for a small server.** `levelrail-cli backup-targets create --name disk --provider local` needs no credentials and no `--path` (it defaults to `local` under the root). Scheduled backups to a local target keep the newest 5 when the database or volume has no count or age rule of its own (`backup.local_keep`, live, seeded by `APP_BACKUP_LOCAL_KEEP`; the newest backup is never removed). A write is skipped with a warning when free disk is below `backup.local_min_free_mb` (default 512, seeded by `APP_BACKUP_LOCAL_MIN_FREE_MB`); 0 falls back to `APP_MIN_BACKUP_DISK_MB`. Deletes stay inside the backup root and never follow a symlink out of it. Data is streamed, so memory use stays small.

A local target lives on the server it protects. It does not help if the server is lost, wiped or its disk fails. Use an off-server target (S3, R2, B2) for data you care about.
</Warning>

<Warning>
The **Local disk** preset points at an S3 server on this machine. Backups stored on the machine they protect are lost with it. It is fine to try things out and wrong for anything you care about.
</Warning>

#### The encryption key

The card shows whether new volume backups are encrypted. The public key is never printed on the page: use **Copy public key** in the disclosure. The private key must be stored off this server, or encrypted backups cannot be restored after a disaster. Until you confirm that you did (`POST /api/v1/backups/encryption-key/ack`), the card keeps a warning. The confirmation is a statement from you, not something the control plane can verify, and it is tied to the public key, so rotating the key asks again.

### SFTP target

An `sftp` target stores backups on any server that offers SFTP over SSH, such as a NAS, a storage box or another VPS. Uploads, downloads, listing, retention pruning, the test connection and the restore drill work as with the other targets.

```bash
# 1. Read the key the server offers. Nothing is sent and nothing is stored.
levelrail-cli backup-targets scan-host-key --endpoint backup.example.com:22

# 2. Compare the fingerprint with one you got from the server owner, then pin it.
levelrail-cli backup-targets create --name nas --provider sftp \
  --endpoint backup.example.com:22 --path backups/levelrail \
  --access-key-id backup-user --private-key-file ~/.ssh/levelrail_backup \
  --host-key "ssh-ed25519 SHA256:..."
```

The dashboard does the same in two steps: **Fetch host key**, then tick that you checked the fingerprint. Pinning is always an explicit action. `--trust-new-host-key` pins whatever the server shows at that moment and prints it (trust on first use, only when you ask for it). Create and update refuse a target without a pinned key.

What the SFTP target does:

- **Host key pinning is required.** The connection is refused unless the server presents the pinned key type and SHA-256 fingerprint. A changed key fails with a clear error and is never accepted automatically. Re-pinning (`--host-key` on update, or the form) needs the credentials sent again in the same request.
- **Credentials** are a password or a private key (with an optional passphrase). They are write-only, stored encrypted with the master key, and never returned by the API or written to logs. The pinned host key is public and is shown.
- **Network policy.** Private, loopback and cloud metadata addresses are refused when connecting. The `backup.sftp_allow_private_networks` runtime setting allows private and loopback addresses (for a NAS on your LAN); metadata and link-local addresses stay refused either way.
- **Remote path.** The path is the base directory. A path or object key containing `..` is refused, and every object is addressed under that base. Relative paths start in the SSH user's login directory.
- **Limits.** Connect and idle timeouts, the number of simultaneous connections, and listing depth and size are runtime settings (`backup.sftp_*`, see [Runtime settings](/runtime-settings)). Nothing is run through a shell.
- **Atomic writes.** Objects are written to a `.partial` name and renamed into place. Interrupted uploads are not retried automatically; the next backup run starts again.
- **Test connection** writes, reads back and deletes a small probe object and reports latency. Free space is shown only when the server supports the `statvfs@openssh.com` extension.

What is verified and what is not:

- Verified by automated tests against an in-process SFTP server: upload, download, list, delete, the probe, password authentication, refusal of a changed host key, refusal of a missing pin, path traversal checks, private address refusal, and that credentials are not echoed.
- Not verified in CI: private key authentication against a real OpenSSH server, servers that need keyboard-interactive or certificate authentication (not supported), very large transfers, chrooted or Windows servers, and servers that reject the `posix-rename` extension (a remove-then-rename fallback is used and has not been exercised against one).
- Symbolic links on the server are not followed when listing. A link inside the base directory that points elsewhere could still be followed by the server on read or write, so give the SSH user a directory it owns, or a chroot, and do not rely on this client to contain it.
- A target that lives on a machine you control is still a copy you must keep: test it with `backup-targets test` and a restore drill.

### NAS target (NFS or SMB share, or SFTP)

A NAS can receive backups in two ways. SFTP needs no share: use the [SFTP target](#sftp-target) and point it at the NAS. For NFS or SMB, first register the folder as a [network share](network-shares.md), then connect it as a destination:

```sh
levelrail-cli network-shares create --name nas --protocol nfs --host nas.lan --remote-path /volume1/backups
levelrail-cli backup-targets create --name nas --provider share --share nas --path levelrail --json
levelrail-cli backup-targets test <id>
```

In the dashboard, choose **NAS share** in the connect dialog. It shows the setup steps for Synology, TrueNAS, Unraid and QNAP, can test the share before saving, and writes, reads back and removes a test file after saving.

- The share is mounted by Docker into a short lived helper container for each operation and the volume is removed afterwards. The host needs `nfs-common` or `cifs-utils`.
- `--path` is a folder inside the share. Dumps and archives are stored under their usual keys, and restic repositories under `restic-volumes`.
- Prefer NFS or SFTP: restic repositories on SMB are known to be fragile. For SMB use a dedicated NAS user, because Docker keeps the password in the volume options.
- Point in time recovery (base backups and WAL shipping) is not supported on a share target.
- A share that is used by a destination cannot be deleted.
- Maintenance (prune and check) also runs for repositories that only hold manual snapshots.

### Orphaned data

Deleting a database or app does not delete its Docker volumes, so a mistaken delete never destroys data. Volumes this control plane created whose database or app no longer exists are listed under **Orphaned data** with size, age, which resource they belonged to, and the last backup of it (a volume with no backup is flagged).

- **Inspect** shows the volume, its role (data, certificates, WAL archive), its creation time and its last backup.
- **Reclaim** deletes the volume after you type its name. The server re-checks that it is still orphaned and not mounted, so a volume an app started using again is refused. Database volumes (`db-*`) are listed but locked: reclaim refuses them.
- Nothing is ever deleted automatically.
- When orphaned data exceeds `APP_ATTENTION_ORPHAN_BYTES` (default 1 GiB), a recommendation appears on the dashboard.

To destroy the data together with the resource, tick **Also delete the data** in the database or app delete dialog, or pass `--delete-data --confirm NAME` on `levelrail-cli databases delete` and `levelrail-cli apps delete`. The API takes `?delete_data=true&confirm=NAME` and needs `write:sensitive`. It only works for resources on the control plane's own node, and the volumes are removed after the containers are gone, so a teardown that has not finished leaves them listed as orphaned data instead.

```bash
levelrail-cli backups orphans list
levelrail-cli backups orphans reclaim app-web-uploads --confirm app-web-uploads
```

Coverage, protect-all and orphaned data are instance wide. Members of non-default teams cannot reach them.

## New volumes are protected automatically

`backup.auto_protect_volumes` is on by default. A volume attached from now on, by any path, gets a daily backup (kept 7 daily, 4 weekly, 6 monthly) as soon as a backup target exists. The target is `backup.auto_protect_target` when set, otherwise the oldest off disk target, otherwise a local one (which is not a backup).

- Volumes that were already attached before the upgrade are not changed. Use **Protect all** on the Backups page.
- Shares, canary and temporary environments are skipped.
- Clear a volume's schedule to opt it out. It is not scheduled again.
- A run missed while the server was down starts on the next pass.

Incremental repositories are pruned once a week and one slice of their data is read back, so everything is read after `backup.repo_check_subsets` checks. A failed check shows on the Backups page and in `backups coverage` (`repository_problems`). See [Runtime settings](/runtime-settings#data-retention) for the knobs.

Restore drills of SQLite files also run `PRAGMA integrity_check`.

## Retention

Retention has two independent dimensions, both optional:

- `retain` (count): keep the newest N successful backups by `started_at`.
- `retain_days` (age): keep only backups less than N days old.

They combine, so a backup is deleted when either rule would remove it. With `retain: 7` and `retain_days: 30`, you keep at most the 7 newest backups, and never anything older than 30 days. `0` disables a dimension, and `0` for both disables pruning.

<Warning>
Only succeeded backups are ever pruned. Running and failed attempts are kept regardless of age or count, since you may need a failed attempt's logs.
</Warning>

Pruning runs after every scheduled backup that succeeds, not after manual ones. A pruning failure is logged and does not fail the backup, which is already durably recorded. The dashboard's schedule form defaults a new database's "keep last N backups" to 7 and "delete backups older than (days)" to 0 (no age limit).

## Delete one backup on demand

Retention removes old backups automatically. To delete one specific backup right now without touching the schedule:

- CLI: `levelrail-cli backups delete <database> <backup-id>` or `levelrail-cli app-volume-backups delete <app> <volume> <backup-id>`
- API: `DELETE /api/v1/databases/{name}/backups/{historyId}` or `DELETE /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}`
- Dashboard: the Delete action on every non-running backup row, behind a confirm dialog.

Naming the exact backup ID is the confirmation, so there is no `--confirm` flag. The stored object is removed first (best effort), then the history row. If the object is already gone, the target was deleted, or storage returns an error, the failure is logged and the row is removed anyway, so an explicit delete is never stuck in the history. A backup that is still `running` cannot be deleted (`409`). The endpoint needs `write:sensitive`.

## Alert on a missing or failing backup

A `restore_drill_failed` rule fires while any resource's latest restore drill is failed. A `backup_missing` alert rule watches each database's and app volume's backup schedule. It fires when the last successful backup trails the expected interval by more than the rule's `for_duration` (default 6 hours). It reads the same schedule and history rows the scheduler uses, so it catches both a schedule that silently stopped running and repeated failures with no recent success. It notifies through your normal alert channels. See [Observability](/alert-rules-and-channels#alert-rules) for the rule table and setup.

## Registry credentials

Registry credentials authenticate to external registries such as Docker Hub or ghcr.io, so deploys can pull private images.

<Steps>
<Step title="Create the credential">

```bash
levelrail-cli registry-credentials create \
  --name ghcr-private \
  --registry-host ghcr.io \
  --username you \
  --password ghp_...
```

`--expires-at RFC3339` records an expiry you already know, such as a GitHub token's.

</Step>
<Step title="Reference it from app.yaml">

```yaml
services:
  web:
    build:
      type: image
      image: ghcr.io/you/private-app:latest
      registryCredential: ghcr-private
```

</Step>
<Step title="Test it before the next deploy relies on it">

```bash
levelrail-cli registry-credentials test <id>
```

</Step>
</Steps>

`expires_at` is informational: it drives a healthy, expiring soon, or expired badge (like TLS certificates), and nothing blocks a deploy from using an expired credential. There is no automatic rotation.

## The built-in container registry

The built-in registry is Levelrail's own `registry:2` container, a local image distribution point with no external dependency. It is separate from registry credentials above.

### Enable it

```bash
levelrail-cli registry enable --host registry.internal.example
```

This calls `PUT /api/v1/settings/registry` with `enabled: true` and the host. It generates the fixed username `levelrail` and a random password, and returns the password once. If you lose it, disable and re-enable to get a new one. Later calls (changing the host, re-enabling) leave existing credentials untouched.

```text
enabled:         true
host:            registry.internal.example
username:        levelrail
has_credentials: true
status:          running

password:        <printed once, never again>

This password is shown once and never again. Store it now, e.g.:
  docker login registry.internal.example -u levelrail
```

`levelrail-cli registry disable` (`DELETE /api/v1/settings/registry`) clears the generated credentials and is idempotent.

### Browse repositories and tags

Repositories and tags come from the running registry's HTTP API v2 catalog, authenticated server-side, so the caller never needs the password. On the dashboard, the "Existing image" picker when creating an app uses this. On the CLI:

```bash
levelrail-cli registry repositories
levelrail-cli registry tags --repository NAME
levelrail-cli registry-credentials repositories <id>
levelrail-cli registry-credentials tags <id> <repository>
```

## What has been tested, and limits

These ran end to end against a real S3-compatible endpoint (SeaweedFS) and real database containers:

| Check | Result |
| --- | --- |
| Backup and restore-as-new for Postgres, MySQL, MariaDB, MongoDB, and Redis (TLS on) | Row and document counts match the source |
| Backup, verify, and restore-as-new for ClickHouse, KeyDB, and Dragonfly (hyphenated names) | Rows and keys match the source |
| Flip one byte of a stored backup, then verify | Verification fails with a checksum mismatch |
| Restore from that corrupted object | Refused before the database is touched |
| Postgres restore of a dump with a failing statement | Fails and leaves the existing data untouched |
| Postgres point-in-time restore, including after deleting both the data volume and the WAL archive volume | Returns exactly the data from before the target time, from the copy shipped to the bucket |
| MySQL and MariaDB point-in-time restore into a new database, with a row written after the base backup and another after the target time | The new database has the base backup rows and the row before the target, not the later one; the source is unchanged |
| Backup, verify and restore-as-new for MySQL, MariaDB and MongoDB through the API | Seeded rows match in the new database |
| App volume backup and restore-as-new with a directory owned by uid 1234:5678 (mode 750), a 640 file with an old mtime, and a symlink | Owners, modes, mtimes, and the symlink are identical |
| Create a database with the name of a deleted one | Refused until you choose to reuse or discard the old data |
| Free-space floor set absurdly high | Manual triggers return `507`; a major upgrade fails in its first phase and the database is never stopped |

Limits to know about:

- A backup is a logical dump (`pg_dump`, `mysqldump`, `mongodump`, an RDB snapshot). It is consistent per database but not a physical copy. For Postgres, MySQL and MariaDB, use point-in-time restore when you need to recover to an exact second.
- Verification catches a damaged or truncated object. It does not prove the dump restores cleanly. Restore drills do: they restore into a scratch resource, validate it and destroy it, automatically once a week by default. See [Prove your backups work](/prove-your-backups-work).
- Deleting a database keeps its data volume and your backups. See [Managing databases](/managing-databases#stop-start-and-delete).
- The free-space floor protects the control plane's data directory. Nothing watches the Docker host's own disk for a major upgrade's snapshot copy: a copy that runs out of space fails the upgrade before it changes anything.
- WAL and binary logs for point-in-time restore are shipped to the backup target only for databases on the control plane's own node.
- A storage endpoint must resolve to a public address unless `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS=true` is set in the control plane's environment. A local or same-network S3 server needs it, and `storage add` fails with `endpoint_blocked` without it. The name says notify, but the same switch also relaxes webhook checks, so set it only on a host you control. The `minio/minio` Docker Hub image can no longer be pulled; see [Prove your backups work](/prove-your-backups-work) for S3-compatible alternatives with arm64 images.
- Deleting a backup target leaves its stored access key and secret in the secrets store, unreferenced and unreachable through the API but not erased at rest. Registry credentials behave the same way.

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
| `GET` | `/api/v1/backups/health` | `read` |
| `GET` | `/api/v1/backups/coverage` | `read` |
| `POST` | `/api/v1/backups/protect-all` | `write:sensitive` |
| `POST` | `/api/v1/backups/encryption-key/ack` | `write:sensitive` |
| `GET` | `/api/v1/storage/orphans` | `read` |
| `DELETE` | `/api/v1/storage/orphans/{id}` | `write:sensitive` |
| `GET` | `/api/v1/backups/drills?service=&volume=&database=&limit=` | `read` |
| `GET` | `/api/v1/backups/drills/{id}` | `read` |
| `POST` | `/api/v1/backups/drills` | `write:sensitive` |
| `POST` | `/api/v1/backups/protection/refresh` | `write:sensitive` |
| `GET` | `/api/v1/apps/{name}/volumes/{volume}/backup-policy` | `read` |
| `PUT` | `/api/v1/apps/{name}/volumes/{volume}/backup-policy` | `write:sensitive` |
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
levelrail-cli backups delete <database> <backup-id>
levelrail-cli backups list-all [--limit N] [--before RFC3339]
levelrail-cli backups health
levelrail-cli backups protection [--refresh]
levelrail-cli backups drill run --backup ID
levelrail-cli backups drill list [--app A --volume V | --database D]
levelrail-cli backups drill show <drill-id>
levelrail-cli backups volumes list <app> <volume>
levelrail-cli backups volumes policy get|set <app> <volume> [--retain-daily N --retain-weekly N --retain-monthly N --pre-hook CMD --post-hook CMD --pause]
levelrail-cli backups volumes restore <app> <volume> --backup ID [--target-app APP] [--node NODE] [--new-volume NAME]

levelrail-cli app-volume-backups schedule set <app> <volume> --target ID --cron EXPR [--retain N] [--retain-days N]
levelrail-cli app-volume-backups schedule clear <app> <volume>
levelrail-cli app-volume-backups delete <app> <volume> <backup-id>
```

## Troubleshooting

### Scheduled backup not running or missing

Likely cause: The backup schedule is not set, the backup target is not reachable, or the reconciler has not processed the backup task yet.

How to confirm: Check if a schedule is configured: `levelrail-cli backups schedule <database>` or check the database's Backups tab in the dashboard. If a schedule exists, `levelrail-cli backup-targets test <target-id>` should report success. For recent backups: `levelrail-cli backups list <database> --limit 10`.

Fix: Set a backup schedule if one does not exist: `levelrail-cli backups schedule set <database> --target <target-id> --cron "0 3 * * *" --retain 7`. If the target fails the test, fix the credentials or connectivity to the backup storage and try again. Wait a few minutes for the next reconcile pass to trigger the next backup.

Still stuck: See [Backup targets](/backups-and-storage#why-a-backup-target-is-its-own-resource) for target setup, or check control plane logs for backup errors with `lrail logs --since 1h | grep backup`.

### Backup target test fails with "connection refused" or "access denied"

Likely cause: The network path to the backup storage is blocked, or the credentials (access key, secret, or bucket name) are incorrect.

How to confirm: From the node running the control plane, test the connection manually. For S3: `aws s3 ls s3://<bucket> --endpoint <endpoint> --region <region>` with the stored credentials. `levelrail-cli backup-targets test <target-id>` shows the failure reason.

Fix: Verify the credentials match your storage provider (check in your provider's console). Verify the bucket name and that it exists. If using a custom endpoint, check that the URL is reachable from the control plane network. Update the target if needed: `levelrail-cli backup-targets update <target-id> --access-key-id <id> --secret-access-key <secret>`, then test again.

Still stuck: See [Backup targets](/backups-and-storage#quick-start) for each provider's setup steps.

### Backup is old, "Health: 1 missing backup" warning

Likely cause: A scheduled backup failed or is delayed. The most recent backup is older than the schedule implies.

How to confirm: Check the backup history with `levelrail-cli backups list <database> --limit 5` and compare the newest timestamp to the database's cron schedule. `levelrail-cli backups health` shows overall status. If health is not OK, check the Backups page in the dashboard for individual backup statuses and errors.

Fix: Wait for the next scheduled backup to run (the reconciler checks every 15 seconds). If the backup is still not running after the scheduled time passes, trigger a manual backup: `levelrail-cli backups trigger <database> --target <target-id>`. If the trigger fails, check the backup target connectivity as described above.

Still stuck: Check control plane logs for the backup reconciler: `lrail logs --since 1h backup | tail -30`.

### Restore fails or restored data is wrong

Likely cause: The backup file is corrupted, the restore target has incompatible schema, or the backup verification drill never ran.

How to confirm: List available backups: `levelrail-cli backups list <database> --limit 5`. Run a restore drill to verify: `levelrail-cli backups drill run --backup <backup-id>`. A drill that fails means the backup may not restore cleanly.

Fix: Use an older backup (usually safer) and run a drill first to catch issues before a real restore. For a real restore: `levelrail-cli backups restore <database> --backup <backup-id> --confirm <database-name>`. This creates a new database instance from the backup, and you can switch traffic after verifying.

Still stuck: See [Point-in-time restore](/database-upgrades) and [Restore drills](/backups-and-storage) for detailed recovery procedures.

### Registry credentials test fails with "authentication failed"

Likely cause: The username, password, or registry host does not match what the provider has on file, or the token has expired.

How to confirm: Check the credentials are correct: `levelrail-cli registry-credentials get <id>` shows the registry host and username (password is never returned). Test manually from the control plane: `docker login <host> --username <user> --password <password>` should succeed.

Fix: Update the credentials: `levelrail-cli registry-credentials update <id> --username <user> --password <password>`. If the token has an expiry, rotate it at your registry provider first, then update here. Test again: `levelrail-cli registry-credentials test <id>`.

Still stuck: See [Registry credentials](/backups-and-storage#registry-credentials) for setup per provider.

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
