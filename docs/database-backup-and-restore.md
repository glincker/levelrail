---
title: "Back up and restore databases"
sidebarTitle: "Backup and restore"
description: "Back up now or on a schedule, restore in place or as new, branch, verify backups, recover to a point in time and create masked preview branches."
"og:url": "https://docs.levelrail.com/database-backup-and-restore"
---

Start with [Back up now](#back-up-now). Read the warning before any restore in place, because it overwrites data.

## Backups

Every backup, restore, and verify action for a database goes through a backup target: a connected S3-compatible bucket whose access key is stored through the same envelope-encrypted secrets path as any other credential. Create one under **Settings, Backup targets** or with `levelrail-cli backup-targets create` (see [Backup targets](/backups-and-storage)) before anything below works. Every backup, restore, and verify endpoint returns `501` if the control plane has no master key configured.

```mermaid
flowchart TD
  A[Backup target configured] --> B{Backup type}
  B -->|Manual trigger| C[Trigger immediately]
  B -->|Scheduled| D[Cron evaluates schedule]
  C --> E[Dump and upload]
  D --> E
  E --> F[Auto-verify scheduled only]
  F --> G{Verification passed?}
  G -->|Yes| H[Backup succeeded]
  G -->|No| I[Failed auto-verification]
  H --> J{Restore needed?}
  J -->|Destructive| K[Restore in place<br/>overwrites live data]
  J -->|Non-destructive| L[Restore as new<br/>creates fresh database]
  K --> M[Done]
  L --> M
```

### Back up now

```bash
levelrail-cli backups trigger <database> --target <backup-target-id>
```

`POST /api/v1/databases/{name}/backups` records the attempt, starts the dump and upload in the background, and returns `202 Accepted` right away rather than when the work finishes. The handler runs the backup against its own background context, not the request's, because the request context is cancelled the moment the handler returns. Poll `backups list` (or `GET .../backups`) for the result.

```text
$ levelrail-cli backups trigger main --target bkt_ax7f2j1kd
backup "bkh_p93kd7z1q" for database "main" started; check "levelrail-cli backups list main" for status

$ levelrail-cli backups list main
ID              LABEL  TARGET         STATUS     SIZE     STARTED               FINISHED
bkh_p93kd7z1q          bkt_ax7f2j1kd  succeeded  2148291  2026-09-12T03:00:01Z  2026-09-12T03:00:14Z
```

Add `--label TEXT` to give a manual backup a short name (up to 80 characters, no control characters). The label appears in a `LABEL` column of `backups list` and in a `label` field of the history JSON; the API takes it as `label` in the `POST /api/v1/databases/{name}/backups` body. Backups started without a label show it empty.

```bash
levelrail-cli backups trigger main --target bkt_ax7f2j1kd --label before-schema-change
```

On the dashboard, use the target picker and **Back up now** button in the **Backups** card on a database's Overview tab. A manual backup is refused with `507` when the control plane's data directory has less than `APP_MIN_BACKUP_DISK_MB` free (default 256), because the backup history row is written there.

### What a backup holds

A Postgres, MySQL or MariaDB backup covers every logical database on the server, including the ones created for app logins, plus their logins and grants. There is nothing to turn on. Restore as new and recovery drills load all of them.

- The databases are saved one after another, so they are not one instant in time. Use point-in-time restore when you need that.
- If any database cannot be dumped, the whole backup fails and the error names it.
- A login that already exists on the target keeps its current password.
- On Postgres each extra database is loaded into a new one and swapped in, so a failed load leaves the original as it was. MySQL and MariaDB replace it directly, so tick the safety backup.
- A backup taken before this behaviour holds the main database only. The restore dialog says so.
- ClickHouse backups still hold the main database only.

The restore dialog lists the databases with their size and login count, and you can clear the ones to leave alone. From the CLI, repeat `--database`:

```sh
levelrail-cli backups restore mydb --latest --database shop --database blog
```

The backup list API returns the same detail in `contents`, and the restore request takes `databases`.

### Export, import and clone

```bash
levelrail-cli databases export <database> --out main.dump
levelrail-cli databases export <database> --latest --out - > main.dump
levelrail-cli databases import <database> --in main.dump
levelrail-cli databases import <database> --in - --force --yes < main.dump
levelrail-cli databases clone <database> <new-name>
levelrail-cli databases clone <database> <new-name> --backup <backup-id>
```

`export` takes a new backup and downloads it once it succeeds. Add `--latest` to skip the new backup and download the newest succeeded one. The dump is the backup object as stored, so an encrypted backup stays encrypted, and the format is whatever that engine's backup runner writes. Downloading needs `read:sensitive`, the same as `backups download`.

The command waits up to `--wait` for the fresh backup. The default is 15 minutes, and the `LEVELRAIL_EXPORT_WAIT` environment variable sets a different default. Progress goes to stderr and stdout carries only the dump. The command refuses to print a dump to a terminal, writes the file with mode `0600`, and replaces an existing file only with `--force`. If the backup fails or the wait runs out, it exits with an error that names the backup to check. `--target` picks the backup target when more than one is configured.

`import` is the reverse of `export`: it streams a dump from a file or stdin into a running database of the same engine (Postgres, MySQL, MariaDB, MongoDB, Redis or Valkey; Valkey shares the Redis path). KeyDB and Dragonfly databases are refused with `400` by `import`. An encrypted export from `export` is decrypted with the instance key and restored, on the same instance only; an export from another instance is refused. A gzip or zstd compressed dump, such as `dump.sql.gz` or `mongodump --archive --gzip`, is decompressed by the server. A `pg_dump` custom format archive is refused: make a plain dump with `pg_dump --format=plain --no-owner --no-privileges`. When the database rejects the dump, the answer is `422` with the database's own error line (quoted values and secrets masked) and the kind of problem; other restore failures answer `502` without engine output. The dump is never logged. A database that already holds data is refused unless you pass `--force`, which also asks you to type the database name; `--yes` skips that prompt and is required with `--in -`. The route is `POST /api/v1/databases/{name}/import` and needs the root ability, like an in-place restore. The largest accepted dump is the `databases.import_max_bytes` setting (default 1 GiB). It applies to the upload and to the decompressed dump, and the CLI refuses a larger file before uploading. The upload is received in full first, so a bigger or interrupted one fails with `413` or `400` before anything is restored. The audit log records the database name, byte count and outcome, never the dump.

`clone` creates a new database from a backup of the source. Without `--backup` it takes a fresh backup first and waits for it, the same as `export`. It can also set `--version` for a different engine version and `--project` for the project the new database joins. The source is never changed. The command prints the started clone and returns. Check progress with `levelrail-cli databases get <new-name>`.

On the dashboard, the **Data transfer** card on a database's Overview page offers the same three actions plus **Back up now**. **Back up now** picks a backup target (the first one by default) and starts a backup through the existing backup endpoint; the button shows as running while the newest history row is running, and it needs `write:sensitive`. **Download latest dump** streams the newest succeeded backup (it does not take a new one, so run a backup first for current data) and needs `read:sensitive`. **Clone** is prefilled with `<name>-clone` and starts a restore into a new database from that backup, which needs `write:sensitive`. **Import** takes a dump file, checks first whether the database already holds data, and for a non-empty database asks you to type its name before replacing it. It shows upload progress and the server's own error text, and needs `root`. Controls you lack the ability for are disabled with one line saying why.

Built and unit tested with fakes (`cmd/levelrail-cli/databases_export_test.go`, `databases_clone_test.go`, `databases_import_test.go`). `export`, `clone` and a plain dump `import` ran against a managed Postgres database on a real host (arm64 Ubuntu VM, 2026-11-08), as did a Redis import guard check. Other engines have no real-host run.

### Scheduled backups

```bash
levelrail-cli backups schedule set <database> --target <id> --cron "0 3 * * *" [--retain N] [--retain-days N]
levelrail-cli backups schedule clear <database>
```

`PUT /api/v1/databases/{name}/backup-schedule` stores a target, a standard 5-field cron expression, and retention settings. `retain` keeps the last N successful backups and `retain_days` deletes anything older than N days. They are independent, and `0` means no limit. See [Retention](/restore-and-retention#retention).

The cron expression is validated when you set it, so a typo is a `400` instead of a silently skipped tick. A scheduler inside the control plane evaluates every schedule on its own tick, and nothing else needs to be running. On the dashboard, use the schedule form at the top of the **Backups** card.

A database schedule is read in UTC unless you give it a time zone. Set an IANA name such as `Europe/Berlin` in the schedule form's time zone field, or pass `--timezone` to `backups schedule set`. Omitting the flag keeps the saved zone, and `--timezone ""` goes back to UTC. An unknown name is refused. Only database schedules store a time zone: volume backup schedules do not.

Every scheduled backup that succeeds is automatically re-verified right after. The verification badge shows "Auto-verified" or "Failed auto-verification" with `checked_by: "scheduler"`. Manual backups get no automatic follow-up, so verify those yourself.

If the control plane is down when a scheduled backup should fire, that run is missed. It is not queued or replayed on restart.

**Pause schedule** on a database's backup schedule stops new runs and keeps the schedule, target and retention. A warning stays on it until you choose **Resume schedule**. Volume backup schedules have the same control.

Turning off point-in-time restore asks first: new changes stop being archived, and existing base backups and archived logs are kept.

### Restore in place (destructive)

```bash
levelrail-cli backups restore <database> --backup <backup-history-id> [--confirm <database-name>]
```

<Warning>
`POST /api/v1/databases/{name}/restore` is the most destructive endpoint in the API. It overwrites the target database's live data in place, with no undo short of restoring from a different backup. It needs the `root` ability.
</Warning>

Both the CLI and the dashboard require the database's exact name to confirm. In the CLI, pass `--confirm <name>` to skip the prompt: a script without both `--confirm` and a terminal is refused. The dashboard's restore dialog keeps its button disabled until the text matches. Only a succeeded backup can be the source, and the server returns `409` for a running or failed attempt.

```text
$ levelrail-cli backups restore main --backup bkh_p93kd7z1q --confirm main
restore "rsh_k2n8fq31z" of database "main" from backup "bkh_p93kd7z1q" started; check "levelrail-cli backups restores main" for status
```

List past attempts with `levelrail-cli backups restores <database>`.

**Back up the current data first.** The restore dialog offers this, ticked by default, when the database has a saved backup target. In the CLI, add `--safety-backup`; the API takes `"safety_backup": true`. If that backup fails, nothing is restored.

**Pause the apps while restoring.** Off by default. The dashboard offers a checkbox when apps use the database. In the CLI, add `--pause-apps`; the API takes `"pause_apps": true` and answers with `paused_apps`.

- The linked apps that are running or asleep are stopped before the safety backup and the restore, and started when the restore ends, whether it succeeded, failed or was canceled. A sleeping app stays asleep: traffic cannot wake it during the restore, and wakes it as usual afterwards.
- Apps you had already stopped stay stopped, and so does an app you stop during the restore. An app that was stopped before the restore is not held: it can still be started by hand while the restore runs, so leave it stopped until the restore ends.
- A running job of a linked app refuses the restore before anything is stopped: wait until it ends.
- Jobs of a paused app are skipped during the restore, also when you run them by hand.
- A paused app cannot be started until the restore ends. An app with replicas on several servers is stopped on all of them.
- You need the `deploy` ability on every app to be paused. A protected app, an app on an offline node or a Kubernetes cluster, a rollout budget, or saved changes that wait for approval refuse the request before anything is stopped.
- If one app cannot be stopped, the others are started again and nothing is restored. The restore's error does not name the app, the server log does.
- If an app cannot be started again, for example because a change saved meanwhile waits for approval, it stays stopped. Its activity and the restore's entry in the history say so.
- If the control plane restarts during the restore, the apps are **not** started for you, because the database may be half restored. The restore is marked failed, its entry in the history lists the apps you may see, and each app gets an entry in its activity. An app that was asleep is stopped, so traffic cannot wake it. Check the database, run the restore again if needed, then start them.

### Restore as new (non-destructive)

```bash
levelrail-cli backups restore-as-new <database> [--backup <id> | --latest] --new-name <name> [--version V] [--project ID] [--all-databases]
```

`POST /api/v1/databases/{name}/restore-as-new` creates a brand-new database and restores the backup into it, never touching the source's live data. Use it to test a migration or stand up a staging copy. The new database inherits the source's engine, and its version unless you pass `--version`. It needs `write:sensitive`, not `root`, because the worst case is an extra database you can delete like any other.

When the backup holds several databases, only the main one is copied. The other databases and the logins are left out unless you pass `--all-databases` (`"all_databases": true` in the API). Branches, preview databases and app restores to another server always copy the main database only. An in-place restore of chosen databases leaves the server's logins as they are.

```text
$ levelrail-cli backups restore-as-new main --backup bkh_p93kd7z1q --new-name main-staging
clone-restore "clr_h4t9wpq2m" of database "main" from backup "bkh_p93kd7z1q" into new database "main-staging" started; check "levelrail-cli backups clone-restores main" for status
```

With `--wait`, a successful run also prints the `databases link` command that connects the new database to an app.

On the dashboard, **Restore** and **Restore as new** sit side by side on every succeeded row of the backup history table. They are separate buttons, not a mode toggle, so the safe action never looks as dangerous as the destructive one. The **Restore as new** dialog fills in `<database>-staging` as the name (numbered from 2 if taken), and the message shown after you start it can open the new database. Past attempts show in their own history tables on the same card, and `levelrail-cli backups clone-restores <database>` lists them on the CLI. A failed restore-as-new leaves the new database in place in whatever state the failure left it: delete it and retry.

### Branch a database

```bash
levelrail-cli databases branch create <source> <new-name> --from-backup <id>
levelrail-cli databases branch create <source> <new-name> --at 2026-11-01T09:30:00Z
```

`POST /api/v1/databases/{name}/branches` creates a new, independent database from a succeeded backup of the source, or, with `--at`, from a point in time. It reuses the restore-as-new path, so it takes minutes and reads from the backup bucket. The source is never changed.

The branch has the source's engine, version and size preset. It gets its own generated credentials (nothing is copied from the source), no linked apps and no pooler until you enable one. The name must be new and valid, and the usual database quota and free disk checks apply. It needs `write:sensitive`, like restore-as-new.

`--at` needs point-in-time recovery enabled on the source and a time inside its recoverable window. It is available for MySQL and MariaDB; for Postgres, branch from a backup. On the dashboard, the **Branch** button on the database page opens a dialog where you name the branch and pick a backup or a time.

### Restore safety checks

A Postgres restore replays the dump in one transaction with `ON_ERROR_STOP`: a failing statement rolls everything back and the restore reports failure, so a damaged or partial dump leaves existing data untouched.

Before any restore (in place or restore-as-new), the stored object is hashed in a first pass and compared with the checksum recorded at backup time. A corrupted object is refused with `object is corrupted` and the database is not touched. Backups taken before checksums were recorded skip that pass. Restore-as-new, and in-place restore into a freshly created container, also wait until the server accepts TCP connections, so a restore does not race a database that is still initialising.

### Verify a backup

```bash
levelrail-cli backups verify <database> --backup <backup-history-id>
levelrail-cli backups verifications <database> --backup <backup-history-id>
```

`POST /api/v1/databases/{name}/backups/{historyId}/verify` re-downloads the stored object and checks it for corruption. Like trigger and restore, it returns `202` immediately and does the work in the background. Use `backups verifications` or the badge on the dashboard to see results.

The checks are:

- checksum match,
- size match,
- a lightweight structural check: the RDB header for Redis-family engines, and the completion trailer that `pg_dump`, `mysqldump`, and `mariadb-dump` write last, so a truncated dump fails.

Verification never attempts a live restore against a running database. It proves the object is intact, not that it restores cleanly: a periodic restore-as-new into a scratch database is the only proof of that.

```text
$ levelrail-cli backups verify main --backup bkh_p93kd7z1q
verification "bkv_9wq2ktz4h" of backup "bkh_p93kd7z1q" started; check "levelrail-cli backups verifications main --backup bkh_p93kd7z1q" for status
```

On the dashboard, use the **Verify** button and badge in the Verification column of the backup history table.

### When a backup fails

A failed attempt carries `failure_kind` and `guidance` in the history JSON, for databases and app volumes. The dashboard shows the fix under the error, with **Retry** on the newest failed row. `backups list` prints the cause, the fix and the retry command below the table.

| `failure_kind` | What to do |
| --- | --- |
| `credentials` | Update the access key on the backup target, then Test connection. |
| `destination_unreachable` | Check endpoint, region, bucket and network, then Test connection. |
| `disk_space` | Clean up unused Docker data or free space. |
| `target_missing` | Point the schedule at a current backup target. |
| `object_damaged` | Check the bucket's lifecycle rules and take a new backup. |
| `other` | Read the error and check the database or volume is running. |

### Download or delete a backup

```bash
levelrail-cli backups download <database> <backup-id> > main.dump
levelrail-cli backups delete <database> <backup-id>
```

`GET /api/v1/databases/{name}/backups/{historyId}/download` streams the stored object straight through without buffering, so large dumps are never held whole in memory. It needs `read:sensitive`, one tier above the metadata-only `read` that lists history, because the body can be an entire production database. Only a succeeded backup can be downloaded. On the dashboard, use the **Download** button next to Restore.

Deleting removes the stored object and its history row and does not touch the schedule. See [Delete one backup on demand](/restore-and-retention#delete-one-backup-on-demand).

## Check recovery readiness

From the terminal, `levelrail-cli backups readiness` lists every database and app volume as ready, at risk, not ready or unknown. Add `--check` to exit non-zero unless all are ready. `levelrail-cli backups protect --dry-run` shows the schedules and restore drills it would add, and the same command without `--dry-run` creates them.

Open **Backups** to see, for each resource, whether you could get it back today. Only a resource with proof shows as ready. Anything unproven, such as a copy that may sit on the same server as the data, shows as unknown. Where a surviving copy is known, you also see how much data you would lose if this server failed now.

To fix the gaps, open the protect plan from the same section. It lists the changes that would help and the gaps it cannot fix, and changes nothing until you apply it.

Over the API, `GET /api/v1/backups/readiness` returns the report, `GET /api/v1/backups/protect/plan` returns the plan, and `POST /api/v1/backups/protect` applies it (needs the `deploy` ability).

## Point-in-time restore

Every restore above is snapshot-based: it returns the database to the moment a specific backup (a logical dump) was taken. Point-in-time restore can put a Postgres, MySQL or MariaDB database back to any exact timestamp inside its recoverable window. Postgres replays its write-ahead log, either [into a new database](#postgres-into-a-new-database) or in place. MySQL and MariaDB replay their binary log and restore into a new database, see [MySQL and MariaDB](#mysql-and-mariadb). MongoDB replays its captured oplog onto a backup, into a new database, see [MongoDB](#mongodb).

<Warning>
**Recoverable only from when you enable it, forward**

Point-in-time restore is never retroactive. The moment you run `pitr enable`, Postgres starts continuously archiving its write-ahead log (WAL), and only timestamps from then on can be recovered this way. Anything earlier is recoverable only through an ordinary backup, if one exists. Enable it as early as you reasonably can.
</Warning>

<Steps>
<Step title="Enable continuous WAL archiving">

`pitr enable <database>` turns on `wal_level=replica` and `archive_mode=on` going forward. For MySQL and MariaDB it turns on the binary log instead.

</Step>
<Step title="Take a physical base backup">

`pitr base-backups trigger` runs `pg_basebackup`, the floor a restore replays WAL forward from. Take one periodically: the more recent the latest base backup, the less WAL a restore replays.

</Step>
<Step title="Check the recoverable window">

`pitr status <database>` reports the oldest succeeded base backup's timestamp on one end and the latest instant WAL archiving has provably reached on the other, forced fresh on every call.

</Step>
<Step title="Restore to a timestamp">

`pitr restore <database> --base-backup ID --target-time RFC3339` extracts the base backup, replays archived WAL, and stops at the first transaction commit after `--target-time`.

</Step>
</Steps>

```bash
levelrail-cli pitr enable <database>
levelrail-cli pitr status <database>
levelrail-cli pitr base-backups trigger <database> --target ID
levelrail-cli pitr base-backups list <database>
levelrail-cli pitr restore <database> --base-backup ID --target-time RFC3339 [--confirm NAME]
levelrail-cli pitr restores <database>
levelrail-cli pitr disable <database>
```

```text
$ levelrail-cli pitr status main
enabled since 2026-09-20T00:00:00Z
recoverable window: 2026-09-20T00:00:00Z to 2026-09-22T14:32:07Z

$ levelrail-cli pitr restore main --base-backup bbh_h2n8fq31z --target-time 2026-09-21T09:00:00Z --confirm main
point-in-time restore "pitr_k2n8fq31z" of database "main" to "2026-09-21T09:00:00Z" started; check "levelrail-cli pitr status main" for the database's own condition once it finishes
```

`pitr restore` has the same "type the database's exact name" gate as `backups restore` (`--confirm`, or an interactive prompt) and the same `root` ability, because it is exactly as destructive. A target timestamp outside the recoverable window is rejected with a `409` before anything is touched.

On the dashboard, the Overview page has a **Point-in-time restore** card, separate from the Backups card: an Enable/Disable toggle, the current recoverable window, base backup history with a manual trigger, and a **Restore to timestamp** dialog whose datetime picker is bounded to the recoverable window.

### Restore without looking up a backup id

Leave out `--base-backup` and give a time or a look-back:

```bash
levelrail-cli pitr restore orders --target-time 20m --restore-as orders-1405
levelrail-cli pitr restore orders --target-time 2026-09-21T14:05:00+02:00 --dry-run
```

The CLI reads the recoverable window and picks the newest succeeded base backup that finished before the target (for MongoDB, a backup inside the captured oplog range, as the dashboard does). It shows the backup, the target in UTC and local time, and what happens to the present data, then asks. With `--restore-as`, `--yes` skips the question. An in-place restore still needs the database name, typed or passed as `--confirm`.

- A time needs a zone (`Z` or an offset). A time in the future or outside the window is refused with the possible window.
- If the window cannot be read, or two backups could be the right start, nothing is started and the reason or the candidates are printed. Run again with `--base-backup ID`.
- For Postgres, a base backup taken before a later restore may be on an abandoned timeline, and the history does not say whether that restore was in place. An in-place start then stops; take a new base backup or name one with `--base-backup`.
- The Postgres, MySQL and MariaDB window does not report gaps in the archived log. The MongoDB captured range does.
- If the start gets no answer or a server error, the outcome is unclear. Check `pitr restores <database>` before you try again.

### Postgres into a new database

Add `--restore-as` to recover to any second inside the window without touching the source:

```bash
levelrail-cli pitr restore main --base-backup ID --target-time 2026-09-21T09:00:00Z --restore-as main-recovered
levelrail-cli pitr restores main
```

The API equivalent is `restore_as` in the body of `POST /api/v1/databases/{name}/pitr-restore`, with the same `root` ability as an in-place restore. The source keeps running, and its volumes are only mounted read only.

The new database has the source's engine version, project, environment and resource limits. It stays stopped until its data volume is filled, then starts, replays the log and is promoted. The source's owner role and database are renamed to the new database's name and given the new database's own password.

Limits:

- Roles other than the owner are copied with the source database's passwords. Change them on the new database if it should not share credentials with the source.
- The new database cannot be stopped or started while the restore is filling it.
- Custom engine parameters, public access, pooler settings and backup settings are not copied. A source with raised `max_connections` or similar settings can fail recovery on the default values.
- Point-in-time restore is off on the new database. Enable it there if you need it.
- It only works for databases on the control plane's own node.
- If the restore fails, the volumes it created are removed and the new database is left stopped and empty. Delete it before retrying under the same name.
- A restore cut off by a control plane restart is marked failed at the next boot and cleaned up the same way.

### MySQL and MariaDB

The steps and commands are the same as for Postgres, with three differences.

- **Restore creates a new database.** `pitr restore <database> --base-backup ID --target-time RFC3339 --restore-as NEW_NAME` creates `NEW_NAME` with the same engine and version, loads the base backup into it, and replays the archived binary log up to the target. The source database is never written to, so there is no confirmation prompt and no downtime. A restore without `--restore-as` is rejected with a `400`. There is no in-place restore for these engines.
- **A base backup is a consistent dump, not a physical copy.** `pitr base-backups trigger` runs `mysqldump` (`mariadb-dump` on MariaDB) with `--single-transaction` and records the binary log file and position the dump is consistent with. A restore loads the dump, then replays the log from that position.
- **The window starts when the oldest base backup finished and ends at the last binary log rotation.** `pitr status` reads the server clock and rotates the log in one step, so every event stamped up to the end of the window sits in a closed file. Targets have second resolution, and a restore stops before the first event stamped at or after the target second.

The binary log lives in a `binlog` Docker volume on the same host, mounted at `/var/lib/mysql-binlog`, written in `ROW` format. Closed files are shipped to the backup target under `<database>/binlog/` on the same schedule as Postgres WAL (`APP_PITR_WAL_SHIP_INTERVAL`) and right after every base backup, rotating the active file first. A restore ships the source's closed files before it reads them, so it works from the bucket alone. Local files expire after `APP_PITR_BINLOG_EXPIRE_SECONDS` (default 604800, seven days); base backup retention (`APP_PITR_BASE_BACKUP_KEEP`) prunes the shipped copies the same way it prunes WAL.

Limits:

- The base backup and the replay cover the managed schema, the one named after the database. Other schemas you create by hand, and the `mysql` system schema, are not in a point-in-time restore. Use a regular backup for those.
- The restore renames the schema from the source's name to the new database's name while replaying. Row changes are covered by the live test; schema changes (DDL) inside the replay window have not been tested.
- The official MySQL image ships no `mysqlbinlog`. A MySQL restore starts a short-lived tools container from `APP_PITR_MYSQL_TOOLS_IMAGE` (default `percona/percona-server:8.4`), copies the binary log into it, and streams the converted SQL into the new database. The image must be pullable from the Docker host. MariaDB uses the reader in its own image.
- Shipping covers databases on the control plane's own node only, and enabling needs an S3 compatible backup target, the same as Postgres.
- Turning the binary log on recreates the database container once, over the same data.

### MongoDB

Switch capture on with `pitr oplog enable <database> --target ID`, then take a normal [backup](#backups). `pitr oplog status <database>` reports the range captured without a gap.

```
levelrail-cli pitr restore shop --base-backup BACKUP_ID --target-time 2026-12-11T10:30:00Z --restore-as shop-restore
```

The server restores that backup into a new database, then replays the captured oplog up to and including the target second. The dashboard offers the same on the database's oplog capture card.

- The backup must be of the same database, succeeded, and taken after the captured range began. The target time must be after the backup finished and inside the captured range. A time outside it, or across a gap, is rejected before anything is created.
- The source is never written to. An existing database, volume or container name is never reused.
- If the restore fails, the new database is suspended, its volume removed and the attempt marked failed.
- Only databases on the control plane's own node are supported.

### Why the database goes offline during a restore

A Postgres point-in-time restore replaces the server's own data directory, which cannot happen while the server is running against it. The control plane stops the container, wipes and repopulates its data volume from the base backup, and lets the reconciler bring it back once recovery is configured. A restore therefore takes longer than an in-place logical restore, in proportion to how much WAL there is to replay, not to the database's size.

### WAL retention and disk use

Postgres copies archived WAL into the database's `wal-archive` Docker volume on the same host. The control plane then ships it to the backup target of the newest base backup, under `<database>/wal/` next to the base backups.

- Shipping runs every minute (`APP_PITR_WAL_SHIP_INTERVAL`, a Go duration, `0` disables it) and straight after every base backup, which first forces the current segment out. A segment still being written is never shipped, and an object already in the bucket at the same size is skipped. `pitr status` shows when WAL was last shipped and the last error, on the CLI and the dashboard card.
- A restore pulls the shipped WAL back into the archive volume before it touches the database, so it works even after the database host's disk is lost.
- After every successful base backup the control plane keeps the newest `APP_PITR_BASE_BACKUP_KEEP` (default 3) base backups, deletes older ones and their bucket objects, and removes archived WAL older than the oldest remaining base backup, on the host and in the bucket. A base backup that a point-in-time restore record references is kept.
- When a database has a backup schedule, each scheduled backup of a PITR-enabled database is followed by a base backup, so there is no second schedule to set up. Without a schedule, base backups are manual.

Limits of the remote copy:

- The data loss window after a disk failure is up to one shipping interval of WAL, plus any segment Postgres has not archived yet.
- Shipping covers databases on the control plane's own node only.
- An object that exists at the same size is never re-uploaded. After a total host loss, a re-initialised cluster reuses segment names, and the bucket keeps the original lineage, which is what a restore wants.
- If the bucket is unreachable, shipping fails visibly in `pitr status` and local WAL keeps accumulating on the host.

## Masked branches and previews (Postgres)

Masking rules replace column values in a copy before any app can connect to it. The source database is never changed.

<img src="/assets/screenshots/database-branches-light.png" alt="Levelrail database Branches page with the branch tree and the masking rules editor" className="block dark:hidden" />
<img src="/assets/screenshots/database-branches.png" alt="Levelrail database Branches page with the branch tree and the masking rules editor" className="hidden dark:block" />

```sh
levelrail-cli databases masking set <database> --rule users.email=fake_email --rule users.phone=null
levelrail-cli databases branch create <database> <new-name> --mode anonymized
```

Transforms are `null`, `hash`, `fake_email`, `fake_name` and `fixed:<value>`. Preview databases seeded from a database with rules are masked the same way and are attached only after masking succeeds.

If a rule fails, names a missing table or column, or the engine is not supported, the copy is removed and the branch shows the reason. A successful branch lists the masked columns and row counts, never values.

Changing rules needs the same access as revealing database credentials. Agent tokens may add rules but may not remove or change them.

Limits:

- Only columns with a rule are masked. This is not a compliance guarantee.
- MySQL, MariaDB, MongoDB and other engines cannot be masked yet.
- Masked tables are rewritten, but the copy's write ahead log can still hold original values until it is recycled. Anyone with superuser access to the copy could recover them.
- Full branches, restores and the shared preview strategy are not masked.

### Refresh a branch on a schedule

A staging branch gets old. A refresh replaces its data with a new copy of its parent, and the branch keeps its name, address, credentials and database users. Open **Branches**, then **Refresh** on the branch, or use the CLI:

```sh
levelrail-cli databases branch refresh set <database> <branch> --cron "0 3 * * 1" --timezone Europe/Berlin --confirm <branch>
levelrail-cli databases branch refresh run <database> <branch> --confirm <branch>
levelrail-cli databases branch refresh show <database> <branch>
levelrail-cli databases branch refresh pause <database> <branch>
levelrail-cli databases branch refresh remove <database> <branch>
```

How a refresh works:

- The new copy is made in a temporary database and masked there with the newest rules. Only a finished, masked copy is loaded into the branch.
- The load is one transaction. If any step fails, the branch keeps its old data, the run shows the reason and a warning appears in the inbox.
- The parent is only read, never changed.
- Everything changed in the branch since the last refresh is replaced, and open connections to the branch are closed.

A refresh is refused when:

- the branch is protected, promoted, not ready, or part of a preview
- the branch, or an app linked to it, is in a production or protected environment
- the branch is anonymized and the source database has no masking rules, or the branch is a full copy and the source database has rules
- the branch is schema only or not Postgres, or a database is stopped, being upgraded or on a remote node

The access of the person who set the schedule is checked again before every run. If they lose it, the schedule is paused. Agents cannot set or start a refresh.

A refresh needs one free branch slot and free disk for the temporary copy. The shortest interval, the number of refreshes at once and the runs kept are [runtime settings](/runtime-settings-deploys).

## Next steps

<CardGroup cols={2}>
  <Card title="Managing databases" href="/managing-databases">
    Create, attach and delete databases.
  </Card>
  <Card title="Settings and upgrades" href="/database-settings">
    Public access, TLS, limits, parameters and upgrades.
  </Card>
  <Card title="API and CLI" href="/database-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
