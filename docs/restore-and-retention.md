---
title: "Restore, retention and backup health"
sidebarTitle: "Restore and retention"
description: "Restore volumes and databases, set retention, delete backups, alert on missing backups, and troubleshoot failed backups."
"og:url": "https://docs.levelrail.com/restore-and-retention"
---

## Restore a volume

### What a volume restore does

An in-place restore stops the app, copies the volume's current files to a scratch volume on the same server, extracts the backup, then compares the file count and total size with the backup before starting the app again. If the extract or the check fails, the previous files are put back and the restore is recorded as failed. An app that was already stopped stays stopped. Only one volume restore runs per app at a time.

A backup that does not read as a tar archive is refused before anything is deleted. A SQLite backup (a volume with `sqlite_path` set) is a single database file: restoring it replaces the file at `sqlite_path` and removes its `-wal`, `-shm` and `-journal` files, leaving the rest of the volume as it is. If the volume no longer has a `sqlite_path`, the restore is refused.

The safety copy needs free disk space the size of the volume. If it cannot be made, nothing is changed. The `volumes.restore_skip_safety_copy` setting turns it off:

```
levelrail-cli settings runtime set volumes.restore_skip_safety_copy true
```

If the control plane restarts during a restore, the app stays stopped and nothing is put back by itself. Put the previous files back, run the restore again or start the app as it is, on the Recover page or with [`levelrail-cli recover interrupted`](/recovery#moves-and-restores-a-restart-cut-off).

### Restore to a new volume, app or node

`POST /api/v1/apps/{name}/volumes/{volume}/restore-to` restores a volume backup into a new volume and never writes to an existing one. It takes an optional `target_app` (names the volume for that app so deploying it mounts the data), an optional `node_id`, and an optional `new_volume_name`. A chosen name must start with the owning app's volume prefix (`app-<app>-`) and must not fall under another app's longer prefix, such as `app-web-api-` when the owner is `web`. On the CLI:

```bash
levelrail-cli backups volumes restore <app> <volume> --backup ID [--target-app APP] [--node NODE] [--new-volume NAME]
```

### Restore a whole app onto another server

In the dashboard, open Backups and choose "Restore to a new server". Pick the app and the node, review, then start. Each volume and database ends as Done or Failed with the reason. The same from the CLI:

```bash
levelrail-cli backups restore-app <app> --node NODE --dry-run
levelrail-cli backups restore-app <app> --node NODE
```

The command waits for every item and exits 5 if one fails, or 6 after `--timeout` (default `LEVELRAIL_RESTORE_WAIT_TIMEOUT`, else 30m; restores keep running). `--no-wait` returns at once. Results are new volumes and databases: point the app at them when you are ready.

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

For an app installed from a template, the plan can also offer a [backup recipe](/prove-your-backups-work#backup-recipes-for-template-apps). It lists the commands it would run and is applied only when you tick it, or pass its `--recipe APP/VOLUME=FINGERPRINT`.

A manual backup is refused with `409` while a restore, import, sleep or wake runs on that database, so it cannot capture half-written data. An in-place restore into a stopped database is refused too: start it first, or restore the backup as a new database. A restore that was running when the control plane restarted is marked failed and can be run again.

## Retention

Retention has two independent dimensions, both optional:

- `retain` (count): keep the newest N successful backups by `started_at`.
- `retain_days` (age): keep only backups less than N days old.

They combine, so a backup is deleted when either rule would remove it. With `retain: 7` and `retain_days: 30`, you keep at most the 7 newest backups, and never anything older than 30 days. `0` disables a dimension, and `0` for both disables pruning.

<Warning>
These two rules only prune succeeded backups. Failed attempts expire separately, with the "Restore and drill history" cleanup window. The newest failure of each database, volume and compose service is always kept, and so are running attempts.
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

## Troubleshooting

### Scheduled backup not running or missing

Likely cause: The backup schedule is not set, the backup target is not reachable, or the reconciler has not processed the backup task yet.

How to confirm: Check if a schedule is configured: `levelrail-cli backups schedule <database>` or check the database's Backups tab in the dashboard. If a schedule exists, `levelrail-cli backup-targets test <target-id>` should report success. For recent backups: `levelrail-cli backups list <database> --limit 10`.

Fix: Set a backup schedule if one does not exist: `levelrail-cli backups schedule set <database> --target <target-id> --cron "0 3 * * *" --retain 7`. If the target fails the test, fix the credentials or connectivity to the backup storage and try again. Wait a few minutes for the next reconcile pass to trigger the next backup.

Still stuck: See [Backup targets](/storage-and-volumes#why-a-backup-target-is-its-own-resource) for target setup, or check control plane logs for backup errors with `lrail logs --since 1h | grep backup`.

### Backup target test fails with "connection refused" or "access denied"

Likely cause: The network path to the backup storage is blocked, or the credentials (access key, secret, or bucket name) are incorrect.

How to confirm: From the node running the control plane, test the connection manually. For S3: `aws s3 ls s3://<bucket> --endpoint <endpoint> --region <region>` with the stored credentials. `levelrail-cli backup-targets test <target-id>` shows the failure reason.

Fix: Verify the credentials match your storage provider (check in your provider's console). Verify the bucket name and that it exists. If using a custom endpoint, check that the URL is reachable from the control plane network. Update the target if needed: `levelrail-cli backup-targets update <target-id> --access-key-id <id> --secret-access-key <secret>`, then test again.

Still stuck: See [Backup targets](/backups#quick-start) for each provider's setup steps.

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

Still stuck: See [Registry credentials](/storage-and-volumes#registry-credentials) for setup per provider.
