---
title: "Control plane backup and restore"
sidebarTitle: "Control plane backup"
description: "Back up the Levelrail control plane SQLite database with a verified snapshot taken while the server runs, and restore it offline."
"og:url": "https://docs.levelrail.com/control-plane-backup"
---

The control plane keeps everything it knows (apps, domains, tokens, users, encrypted secrets, deploy history) in one SQLite database. A control plane backup is a consistent snapshot of that file, taken while the server keeps running.

You do not need the `sqlite3` binary: `levelrail-cli upgrade backup-now` (or **Back up now** in the dashboard) takes a verified snapshot on any host.

This is separate from [database and volume backups](/backups-and-storage), which protect the data of the apps you deploy.

```mermaid
flowchart TD
  A["Interval elapses<br/>(APP_CONTROL_PLANE_BACKUP_INTERVAL, default 24h)"] --> B["VACUUM INTO<br/>a new snapshot file"]
  U["Before an upgrade with<br/>pending migrations"] --> B
  B --> C["integrity_check<br/>+ SHA-256 hash"]
  C --> D["Write to<br/>&lt;data dir&gt;/control-plane-backups/"]
  D --> E["Retain newest N<br/>(APP_CONTROL_PLANE_BACKUP_RETAIN)"]
  D -.->|on demand| F["verify: checksum,<br/>integrity, schema_version"]
  D -.->|stop control plane| G["restore-db /<br/>restore-snapshot"]
  G --> H["Current db moved aside as<br/>.before-restore-&lt;timestamp&gt;"]
  H --> I["Start control plane,<br/>reconciler converges"]
```

Snapshots here stay on the same disk as the database; see [disaster recovery](/disaster-recovery) for the off-box, encrypted path that survives losing the machine entirely.

## What is in a backup, and what is not

| In a backup | Not in a backup |
| --- | --- |
| Every app, domain, environment, project and user record | **The master key** |
| API token hashes (browser sessions are in memory and never stored) | App volumes and managed database contents |
| Secrets, still encrypted | The telemetry (metrics and logs) database |
| Deploy history and audit log | TLS private keys held outside the database |
| Alert rules, notification channels, silences and maintenance windows (the off-box backup and replica carry `alerting.db` in the same encrypted bundle) | |

<Note>
**Alerting configuration travels with the off-box backup**

`alerting.db` sits next to `levelrail.db` and holds every alert rule, notification channel, silence and maintenance window. Each off-box backup and continuous replica snapshots it with `VACUUM INTO` and ships it in the same encrypted bundle, and a restore puts both files back together (the old copy is kept as `alerting.db.pre-restore`). A missing `alerting.db` is fine: nothing was configured, and the backup is a bare database as before. The local snapshots under `control-plane-backups` still hold `levelrail.db` only. Channel credentials are envelope encrypted inside `levelrail.db`, so restore with the same master key. A channel created after the snapshot you restore comes back with no credential; edit it and enter the URL or key again. A bundle needs this release or newer to restore; older binaries refuse it as an unsupported manifest version. Restoring a backup without `alerting.db` keeps the current file and says so. If `alerting.db` exists but cannot be read, the backup still ships `levelrail.db` and the manifest carries an `alerting_warning`. The continuous replica checks `alerting.db` for changes on every tick, which costs one extra file stat.
</Note>

<Warning>
**The master key is never in a backup**

Secrets in the database are encrypted with the master key. A restore without the same master key leaves those secrets unreadable. Keep a separate copy of the master key (a password manager or offline vault), and store it apart from the backups. Whoever holds both can read your secrets.
</Warning>

Backups do contain token hashes and encrypted secrets, so every backup route requires a root-scoped token and files are written with mode `0600`.

## Where backups live

Snapshots are written to `<data dir>/control-plane-backups/` and named `levelrail-YYYYMMDDTHHMMSSZ.db` (UTC). Each one is copied with `VACUUM INTO`, checked with SQLite's `integrity_check`, and hashed with SHA-256.

Snapshots sit on the same disk as the database. To survive losing the machine, set up [encrypted off-box backups, key escrow and restore drills](/disaster-recovery), or download snapshots and store them elsewhere.

## Standby copy

A standby copy keeps a current encrypted copy of the control plane database at a second backup target. It is off until you choose a target, and needs an age recipient from the [disaster recovery](/disaster-recovery) settings.

```bash
levelrail-cli control-plane-backups standby set --target <backup-target-id> --interval 5m
levelrail-cli control-plane-backups standby show
levelrail-cli control-plane-backups standby set --off
```

The same card is under Settings, Control plane backup. Each copy is a consistent snapshot, encrypted before upload, written to two alternating objects under `cp-standby/` so storage does not grow. The master key and key files are never included. The status is `fresh` only after the destination was confirmed to hold the current database, and `stale` or `failed` otherwise. `levelrail-cli control-plane-backups standby show` prints the restore command. Keep it off the server, with the age identity: the status is gone when the server is. The settings are `cp_standby.target`, `cp_standby.interval` and `cp_standby.stale_after`. Built-in buckets cannot hold the copy, and only root can change or remove a target while it holds it. After a target or recipient change the status is `pending` until both objects are rewritten.

To restore with only the bucket and the identity, set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` and run:

```sh
levelrail restore --from s3://<bucket>/cp-standby/ --identity identity.txt --dry-run
```

It picks the newest copy that passes every restore check and prints its claimed time. Copies are signed with the master key: with that key in place a signed copy wins over a newer unsigned one, and without it the output says origin and time are unverified. A real restore from a prefix also needs `--yes`, `--install-id <id>` on a server with no database, `--allow-skipped` when a copy was passed over, and `--allow-unsigned` when the pick is marked NOT SIGNED although a master key is in place. Backups made before signing still restore by their full key. If the bucket holds copies from more than one install it refuses and names them: add the install id to the prefix. `cp-replica/` works the same way. A restore from the bucket root or `cp-backups/` says when a copy is newer than the newest full backup.

Turning the standby copy off or pointing it at another target does not delete copies already written to the old target. Remove them there if you no longer want them.

## Automatic snapshots

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_CONTROL_PLANE_BACKUP_INTERVAL` | `24h` | How often a scheduled snapshot is taken. Go duration syntax. `0` disables scheduled snapshots. |
| `APP_CONTROL_PLANE_BACKUP_RETAIN` | `5` | How many scheduled snapshots to keep (1 to 365). Older scheduled ones are deleted, the newest verified one never is. Also a live setting. |
| `APP_CONTROL_PLANE_BACKUP_MIN_FREE_MB` | `512` | A scheduled snapshot is skipped with a warning when free disk is below this plus the last snapshot size. `0` turns it off. Also a live setting. |

Manual snapshots (created from the CLI or API, or with a **Back up now** or fix button) are never deleted automatically.

Safety snapshots that Levelrail takes on its own (before an upgrade, a rollback or a database migration, and when a scheduled upgrade fires) are a separate automatic class. The control plane keeps the newest `cp_backup.automatic_retain` of them (default 15, about 5 upgrades because one scheduled upgrade can take 3, env `APP_CONTROL_PLANE_BACKUP_AUTOMATIC_RETAIN` seeds the default, live setting). A snapshot named by an unfinished upgrade or a staged restore is kept (nothing automatic is pruned while an upgrade journal cannot be read), and one you pick with `rollback --restore-backup` becomes manual. Snapshots written by earlier releases carry no class, so they are treated as manual: delete the ones you do not need.

### Rotation, status card and restore test

Scheduled snapshots rotate on their own. After each run the control plane keeps the newest `cp_backup.retain` scheduled snapshots (default 5, so about 5 days at the default 24h interval) and deletes the older ones. Before it writes a snapshot it checks free space and skips the run, with a warning, when the disk holding the backup folder is below `cp_backup.min_free_mb` (default 512) plus the last snapshot size. All three keys are live settings, so a change applies without a restart:

```bash
levelrail-cli settings runtime set cp_backup.interval 12h
levelrail-cli settings runtime set cp_backup.retain 7
levelrail-cli settings runtime set cp_backup.min_free_mb 1024
```

The status card in the dashboard (Settings, Control plane backup) shows the last backup, the last skip and the last error, how many copies are kept, free disk space against the floor, when the next backup runs and how many old copies the next clean up removes. The same data is `GET /api/v1/system/backups/status` (root token).

The **Test a restore** button on that card runs a restore test of the newest local backup without touching live data and reports pass or fail. Run the same check from a script with `levelrail-cli control-plane-backups verify <name>`, which exits 1 on a failed check. A real restore is still the offline command in [Restoring](#restoring).

Measured restore times, one run each, synthetic data on a 1 vCPU arm64 server (not an average and not a benchmark of your hardware):

| Control plane database | Restore time |
| --- | --- |
| Small database | 0.27 s |
| 1 GB database | 56 s |

Plan for the restore time to grow with the database size and the disk speed on your own server.

**Status and limits.** Rotation, the free space guard, the status card and the restore test button are covered by unit tests. The rotation has not run on a real host over several days. Only the two restore times above were measured on a server. Snapshots stay on the same disk as the database, so this does not replace the [off-box backups](/disaster-recovery). Tracked in [issue 1847](https://github.com/glincker/levelrail/issues/1847).

### Doctor check

`levelrail-cli doctor` and the dashboard [Status page](/status-page) include a `control_plane_backup` check. It warns when the newest snapshot is older than 3 days (the fix is `levelrail-cli control-plane-backups create`), is ok when a recent one exists, and reports unknown when scheduled snapshots are disabled with `APP_CONTROL_PLANE_BACKUP_INTERVAL=0`. It never fails. See [troubleshooting](/troubleshooting#control-plane-backup-is-stale).

### Stale backup alert

The doctor check only helps when someone looks. To be notified instead, create an alert rule of kind `control_plane_backup_stale`:

```bash
levelrail-cli apps alerts create <app> --name "Control plane backup stale" --kind control_plane_backup_stale --channel-id CHANNEL
```

It fires once the newest snapshot is older than 3 days and sends a resolved notice after the next snapshot lands. Set `--for-duration` (for example `48h`) to change the maximum age. The rule is platform-wide (the app only decides where it is listed), stays quiet when `APP_CONTROL_PLANE_BACKUP_INTERVAL=0`, and also stays quiet before the first snapshot exists. The dashboard's alert rule dialog and the alerting quick setup prompt offer it too. See [observability](/alert-rules-and-channels#alert-rules).

### Before an upgrade

When the server starts on an existing database and this release carries schema migrations that have not been applied yet, it takes a snapshot first. A brand new database is skipped. If that snapshot fails (for example the disk is full), the failure is logged and the migration still proceeds.

To roll back to that snapshot after a bad upgrade, stop the service, install the previous binary and run `levelrail restore-snapshot --list`, then `levelrail restore-snapshot --dry-run latest` to verify it, then `levelrail restore-snapshot latest` (it asks for confirmation; `--yes` skips the prompt). It uses the same checks and the same `.before-restore-<timestamp>` safety copy as `restore-db`. See [Installing](/upgrade-and-uninstall#rolling-back).

### Downgrade guard

If the database has a schema version newer than the binary understands, the server refuses to start and says so. Run a newer release, or restore a snapshot taken by this version.

## Rebuild a lost server

On a fresh server, install Levelrail, stop the service, set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, then run:

```sh
levelrail rebuild --from s3://bucket --endpoint https://s3.example.com --list
levelrail rebuild --from s3://bucket --identity identity.txt --escrow escrow.age --dry-run
levelrail rebuild --from s3://bucket --identity identity.txt --escrow escrow.age
```

It restores the master key, agent CA and app data backup key from the escrow bundle, then the control plane database, and lists what has nothing to restore. Escrow is normally stored apart from the backups, so pass `--escrow` as a file or an `s3://` key. A server that already holds users, apps or databases is left alone unless you pass `--overwrite`. A wrong identity or master key stops it before anything changes.

Then start the service and restore app data with `levelrail-cli control-plane rehydrate plan` and `levelrail-cli control-plane rehydrate run --yes`.

## Taking and managing backups

```bash
levelrail-cli control-plane-backups create
levelrail-cli control-plane-backups list
levelrail-cli control-plane-backups download <name> --out backup.db
levelrail-cli control-plane-backups verify <name>
levelrail-cli control-plane-backups delete <name>
```

Without `--out`, `download` writes the raw bytes to stdout. The same operations are available in the dashboard under Settings, Control plane backup, and over the API (see the [API reference](/api-reference)):

| Method | Path |
| --- | --- |
| `POST` | `/api/v1/system/backups` |
| `GET` | `/api/v1/system/backups` |
| `GET` | `/api/v1/system/backups/{name}/download` |
| `POST` | `/api/v1/system/backups/{name}/verify` |
| `DELETE` | `/api/v1/system/backups/{name}` |

## Verifying a backup

A backup you have never checked is a hope, not a backup. Verification proves a snapshot is still intact without restoring anything:

1. **checksum**: the file's SHA-256 is recomputed and compared with the checksum recorded when the snapshot was taken. Snapshots from before checksums were recorded pass this check with a note.
2. **integrity**: SQLite opens the file read-only and runs `integrity_check`.
3. **schema_version**: the snapshot's schema version must not be newer than this binary supports, otherwise a restore would be refused.

```bash
levelrail-cli control-plane-backups verify levelrail-20260101T000000Z.db
```

The command exits `0` when every check passes and `1` when any fails, so it fits in a cron job or a monitoring script. Over the API the response is `{"name", "ok", "checks": [{"name", "ok", "detail"}], "verified_at"}`; a failed check is still a `200` with `"ok": false`.

The last result is kept in a small file next to the snapshot (no database change) and shows up as `verified_at` and `verified_ok` on each entry of the list response. The dashboard shows a Verify button and a last-verified badge per backup. Deleting a snapshot removes its verification record too.

## Restoring

Restoring is an offline operation on the server, because the database cannot be swapped under a running control plane.

<Steps>
<Step title="Stop the control plane">

The database cannot be swapped under a running process.

</Step>
<Step title="Make the master key available">

The restored server must have the same master key, as `master.key` in the data directory or `APP_MASTER_KEY`.

</Step>
<Step title="Run the restore">

```bash
levelrail restore-db /path/to/levelrail-20260101T000000Z.db
```

The command uses `APP_DATA_DIR` to find the live database.

</Step>
<Step title="Start the control plane">

The reconciler converges your containers toward the restored desired state.

</Step>
</Steps>

`restore-db` first checks the file: `integrity_check` must pass and its schema version must not be newer than the binary. It then moves the current database aside as `levelrail.db.before-restore-<timestamp>` and puts the backup in place. Nothing is deleted, so a mistaken restore can be undone by moving that copy back.

Anything that changed after the snapshot was taken (new apps, tokens, deploys) is gone after a restore. The reconciler converges the containers it knows toward the restored desired state on startup. Containers of apps and databases created after the backup keep running and are not cleaned up until you [review them](/disaster-recovery#after-a-restore-containers-the-backup-does-not-know).

### Rolling back to a local snapshot

`levelrail restore-snapshot` is the friendlier form of the same offline restore for snapshots in the data directory, such as the one taken automatically before a migration:

```bash
APP_DATA_DIR=/var/lib/levelrail-data levelrail restore-snapshot --list
APP_DATA_DIR=/var/lib/levelrail-data levelrail restore-snapshot --dry-run latest
APP_DATA_DIR=/var/lib/levelrail-data levelrail restore-snapshot --yes latest
```

`--list` shows snapshots newest first, `--dry-run` verifies one and changes nothing, and the real run keeps the current database as a `.before-restore` copy.

### Restoring on a new machine

A local snapshot is on the dead machine's disk, so it is of no use there. For a machine that is gone you need the encrypted off-box backup and the escrow bundle: follow the [step by step runbook](/disaster-recovery#runbook-the-control-plane-machine-is-gone), which was run end to end against a real S3 server. The master key must come with you (escrow bundle or `APP_MASTER_KEY`); a trailing newline in a recovered `master.key` is accepted.

## Continuous replica (experimental, off by default)

Scheduled backups bound data loss to a day. Set `APP_CONTROL_PLANE_REPLICA_INTERVAL` (for example `30s`, minimum `5s`) and the control plane re-ships an encrypted snapshot to the same destination whenever the database changed, into two alternating slots under `cp-replica/`. Recovery loses at most the interval plus the ship time. Measured on a laptop against a local S3 server: 88 KB database in 83 ms, 2.8 MB in 234 ms, 13.7 MB in 833 ms. `levelrail-cli control-plane-backups schedule show` and the dashboard card show the last ship, its size and any pending changes. Rationale and the WAL shipping follow-up: ADR 037.

## Next steps

<CardGroup cols={2}>
<Card title="Disaster recovery" href="/disaster-recovery">

Encrypted off-box backups, key escrow, and restore drills.

</Card>
<Card title="Master key rotation" href="/master-key-rotation">

Rotate the key that protects stored secrets.

</Card>
</CardGroup>
