---
title: "Prove your backups work"
description: "Run a restore drill that restores a backup into a scratch resource and checks it, so the last verified restore is green before you need the backup."
"og:url": "https://docs.levelrail.com/prove-your-backups-work"
---

A backup file is not a backup until a restore of it has worked. Levelrail separates the two: "last backup" says an object was uploaded, and "last verified restore" says a copy of it was restored into a scratch resource and checked. This guide shows how to get the second one green and what to do when it is not.

For targets, schedules and retention basics, see [Backups and storage](/backups-and-storage).

## What a drill does

A restore drill takes a stored backup and:

1. Checks the object still exists and has the size that was uploaded (detects a deleted or truncated object without downloading it).
2. Downloads it and compares its SHA-256 with the checksum recorded at backup time.
3. Restores it into a scratch resource that is not attached to any app.
4. Validates the result.
5. Destroys the scratch resource, whether the drill passed or failed.

| Resource                        | Scratch resource                                    | Validation                                                                                                                                                                                                |
| ------------------------------- | --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| App volume                      | A new Docker volume named `drill-<id>`              | The restored tree is read back and compared with the archive: file count, bytes, paths, modes, owners, symlink targets and content hashes. It is also compared with the manifest recorded at backup time. |
| Postgres, MySQL, MariaDB        | A throwaway container from the database's own image | The dump is replayed with the normal restore command, then tables are counted. A dump with a failing statement fails the drill.                                                                           |
| Redis, Valkey, KeyDB, Dragonfly | A throwaway container from the database's own image | The snapshot is written into the server, which restarts to load it, then keys are counted. A snapshot the server cannot load fails the drill.                                                             |
| MongoDB, ClickHouse             | A throwaway container from the database's own image | The dump is replayed with the normal restore command, then collections or tables are counted.                                                                                                             |
| Meilisearch, Qdrant, Typesense  | A throwaway container from the database's own image | The snapshot is loaded, then document or point counts are compared with the ones recorded at backup time.                                                                                                 |
| DocumentDB                      | A throwaway container from the database's own image | The dump is restored, then collection counts are compared when they were recorded.                                                                                                                        |
| Anything else                   | None                                                | Object check, checksum and a header or trailer check. This proves the object is whole, not that it replays.                                                                                               |
| SQLite volume snapshot          | None                                                | Checksum and the SQLite file header.                                                                                                                                                                      |

Drills run on the control plane's own Docker daemon. A volume that lives on another node is restored for the drill from the object store, so the drill still proves the backup itself, not that node.

## Run one

Dashboard: open **Backups** and press **Prove restore** on a row. CLI:

```bash
levelrail-cli backups drill run --backup bkh_abc123
levelrail-cli backups drill list --app web --volume data
levelrail-cli backups drill show bkd_xyz789
```

`drill run` waits for the result and exits non-zero when the drill fails, so it works in a script or a cron job. To stop a running drill, use `levelrail-cli backups cancel <drill-id>` or the cancel button in the drill history.

### Restore proof board

The top of the **Backups** page lists databases and volumes with when each was last restored in a drill, the least restorable first: no backup yet, a failed test, never tested, an old pass, needs an off-server copy, then recently tested. The board shows the first eight and links to the full list.

**Run restore test** (or **Run N restore tests**) starts a drill on the newest backup of every resource that has one and lacks a fresh pass. Resources that need an off-server copy first are left out. If the server is at its drill capacity the batch stops there, and the message says how many started.

To make the backup a drill needs, trigger one by hand: `levelrail-cli app-volume-backups trigger <app> <volume> --target ID`. `ID` is a storage destination from `levelrail-cli storage list`.

### Try it against a local S3 server

A destination on the same host, such as `--endpoint http://127.0.0.1:19000`, is refused with `endpoint_blocked` by default, because the control plane blocks loopback and private addresses for outbound storage calls. Set `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS=true` in the control plane's environment and restart it. Despite the name, this one switch also gates storage destinations, and it relaxes the same check for webhooks, so enable it only on a host you control.

The `minio/minio` image is no longer pullable from Docker Hub. Two S3-compatible servers whose Docker Hub manifests list an arm64 build (checked with `docker manifest inspect`) are `chrislusf/seaweedfs` and `dxflrs/garage`. Check the tag you pick the same way before relying on it.

## Automatic drills

Every resource that has a succeeded backup is drilled on its newest backup once per drill interval (default `168` hours, one week; `0` turns scheduled drills off). Change it live in Settings under `backups.drill_interval_hours`; `APP_BACKUP_DRILL_INTERVAL_HOURS` only seeds the default. The result history is on the **Backups** page and in `levelrail-cli backups drill list`.

The same rule also fires for a resource with a succeeded backup but no passed drill within `backups.drill_alert_window_hours` (default `336`, seeded by `APP_BACKUP_DRILL_ALERT_WINDOW_HOURS`, `0` turns the overdue check off), so a stopped scheduler is noticed too. The notice names the resource and never its contents.

A failed drill fires the platform-wide `restore_drill_failed` alert rule. Create it under **Alerts** like any other rule; it resolves when the next drill of that resource passes. A resource also shows **Failing** on the Backups page until then.

While any resource is failing, the drill history card shows a **Fix the failing restore drill** action. It re-checks the latest drill of every resource and, from the first failure's error, says which of these it is: rejected credentials (update the access key on the backup target), an unreachable destination (check the endpoint and use **Test connection**), a full host disk (use **Clean up unused Docker data**), a missing or damaged object (take a new backup), or something else (open the failed drill for its stage and error). **Re-check** clears it once the next drill passes. The same fix is listed by `levelrail-cli fixes list --subject backup`.

## Check the restored data

A drill proves the backup loads. An assertion also proves it holds what you expect: each drill runs your query against the restored copy and fails when the result does not match. `--op` is `true`, `equals` or `at_least`.

```bash
levelrail-cli databases drill-assert mydb --sql "SELECT count(*) FROM users" --op at_least --expected 1
levelrail-cli databases drill-assert mydb          # show it
levelrail-cli databases drill-assert mydb --clear  # remove it
```

In the dashboard, set it on the drill schedule in the database's **Backups** section.

## Prove one app's restore

`levelrail-cli apps drill <app>` runs a restore drill for every volume and database the app owns, one after another, on each resource's newest succeeded backup. It exits `0` when every drill passes and `1` when any fails or has no backup to drill. `--timeout` (default 30 minutes) caps the wait, and `--json` prints `{app, passed, resources, proof}`.

`levelrail-cli backups drill --all` does the same for every app with data on a remote target, one app after another, and exits `1` when any drill fails. Both print the age of the newest backup (the RPO), also returned as `rpo_seconds` by the restore proof API.

`GET /api/v1/apps/{name}/restore-proof` and the **Last proven restore** card on the app overview report the result as one of `proven`, `stale` (the last pass is older than the drill interval), `failing` (the newest drill failed) or `never`, with `N of N resources` proven. The card has a **Run drill** button for admins. To refuse deploys of an app that has no recent proof, turn on the `require_proven_restore` rule in [Deploy policies](/deploy-policies).

### Restore time and data window

The card, `levelrail-cli apps restore-proof <app>` and the API show two measured figures per resource. Neither is ever estimated: without a record they read "not measured".

- **Restore time** (`recovery_ms`) is how long the newest passed drill or verified restore took, with when it was timed.
- **Data window** (`data_window_seconds`) is the age of the newest backup that a drill or verified restore has proven restorable, which is the data you would lose by using it.

The app figures appear only when every resource has one. With more than one resource the restore time is the sum of separate restores (`recovery_basis` is `sum_of_separate_restores`), not one end to end run. Evidence older than `APP_RECOVERY_PROOF_MAX_AGE_HOURS` or a data window over `APP_RECOVERY_PROOF_MAX_DATA_AGE_HOURS` (both default `168`, `0` turns the check off) is flagged `recovery_stale` or `data_stale`. These flags do not change the proof state above.

## Read backup health

The **Backups** page groups every backed up database and app volume by app:

| Column                | Meaning                                                                                                                 |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| State                 | Healthy, Needs attention, Failing, Backed up (restore not tested), or No backup. The reason is printed under the badge. |
| Last backup           | When the newest succeeded backup started.                                                                               |
| Last verified restore | When a drill last passed. "Never verified" means you only know a file exists.                                           |
| Size                  | Total stored size of the resource's succeeded backups.                                                                  |
| Next run              | The next scheduled backup, from the cron schedule.                                                                      |

Terminal view: `levelrail-cli backups health`.

## Restore

Restores never overwrite by default. Pick **Restore** on a volume row for the wizard, or:

```bash
# A new volume next to the original, on the same node
levelrail-cli backups volumes restore web data --backup bkh_abc123

# A new volume that the app "web-staging" will mount when it deploys
levelrail-cli backups volumes restore web data --backup bkh_abc123 --target-app web-staging

# Onto another node
levelrail-cli backups volumes restore web data --backup bkh_abc123 --node node_2
```

The restore refuses a volume name that already exists on the node. For an in-place restore over the live volume, use `app-volume-backups restore`, which asks you to type the volume name.

Encrypted backups are decrypted with this control plane's key. To restore somewhere with no control plane, decrypt by hand:

```bash
age -d -i backup-encryption.key object.tar.zst.age | zstd -d | tar -x -C ./restore
```

For databases, the same Backups row links to the database page, where **Restore as new database** and the point-in-time restore picker live. Point-in-time restore needs PITR enabled on the database first; see [Managing databases](/managing-databases).

## Encryption and the key

New volume backups are compressed with zstd and encrypted with [age](https://age-encryption.org) on the control plane before upload, so the bucket never sees plaintext. The key is generated on first use and written to `backup-encryption.key` in `APP_DATA_DIR` (override the path with `APP_BACKUP_ENCRYPTION_KEY_FILE`).

<Warning>
Copy that file somewhere that is not this server. Lose it and encrypted backups cannot be restored, including after a disaster that destroys the control plane.
</Warning>

Database dumps use the same key, switched on per backup target. New targets encrypt dumps by default. For an existing target, press **Enable encryption** on **Settings, Backup targets** (root only), or run `levelrail-cli backups encryption set <target-id> on`; `get` shows the current state. Only new dumps are encrypted: dumps already in the bucket stay as they are, and restores, drills and verification read both kinds. Encrypted rows show an **Encrypted** badge in the backup list. There is no key export action; the key is the `backup-encryption.key` file above.

Set `APP_BACKUP_ENCRYPTION=off` to keep compression but skip encryption. Older backups taken before this feature stay readable; each backup records how it was encoded.

## Consistency hooks

A running database's files are only consistent if it is quiet. Per volume you can set, from the **Policy** button or `levelrail-cli backups volumes policy set`:

- Command before backup: runs inside the app's container, as the container's own user, never on the host. If it exits non-zero or times out, the backup is not taken and is recorded as failed with a short reason such as `pre-backup hook failed: exit 3` or `timed out`. At the time limit the command and everything it started (its process group, when the image has `setsid`) is killed inside the container, and the after command runs only once the control plane has seen it end. If it has not ended within `APP_BACKUP_HOOK_KILL_GRACE_SECONDS` (default 5, at least 2) more, the reason says it may still be running and the after command still runs.
- Command after backup: always runs, even if the backup or the pre-command failed or timed out, so an app is never left with saving switched off.
- Pause the app: freezes the container while the archive streams. It resumes when the upload ends.

Each hook is cut off after the `backup.hook_timeout_seconds` runtime setting (default 60, seeded by `APP_BACKUP_HOOK_TIMEOUT_SECONDS`), never longer than `APP_BACKUP_HOOK_MAX_SECONDS` (default 600). At most `backup.hook_max_output_bytes` (default 4096, seeded by `APP_BACKUP_HOOK_MAX_OUTPUT_BYTES`) of a failing hook's output is kept, after masking the command text and known secret shapes; the rest is discarded. The output is never written to logs or to the backup's error, and the volume backup list returns it as `hook_output` only to callers who may change that app's hooks, because masking cannot catch a secret the command expands at run time. Both settings apply to the next hook without a restart. Hook errors never include the command, because hooks often carry credentials. No hooks and no schedule are enabled by default.

Setting or clearing a hook needs the `write:sensitive` ability on that app, because a hook is code that runs inside your container. Team roles, protected environments and IAM policies apply as they do for the change itself; callers who cannot change the hooks see `hooks_hidden: true` instead of the commands.

Only one backup of a volume runs at a time, so one run's after command cannot resume an app another run has just frozen. A second manual backup gets `409` with `another backup of this volume is running`, and a scheduled one that overlaps is recorded as failed with the same reason. Each change writes an audit row that says which hook was set or cleared, never the command itself.

`policy set` merges: a flag you leave out keeps the stored value, so setting only `--pre-hook` does not touch the post-hook or the retention counts. Remove a hook on purpose with `--clear-pre-hook` or `--clear-post-hook` (or pass an empty string, as in `--post-hook ''`), and stop pausing with `--no-pause`. If the pre-hook turns saving off, as `save-off` does, always set the matching post-hook in the same change, and check the result with `policy get`.

### Example: a Minecraft world

The backup package knows nothing about game servers. Set these commands on the world volume (replace the RCON password with your own; keep it out of shared shell history):

```bash
levelrail-cli backups volumes policy set mc data \
  --pre-hook 'rcon-cli save-off && rcon-cli save-all flush && sleep 2' \
  --post-hook 'rcon-cli save-on'
```

The pre-command stops autosaves and flushes the world to disk, the archive streams, and the post-command turns saving back on. If RCON is down the backup still runs and carries the `inconsistent:` warning.

## Leave folders out of a volume backup

Caches, thumbnails and transcodes make backups large and can be built again. List them per volume in the **Policy** dialog, one path per line, or on the CLI:

```bash
levelrail-cli backups volumes policy set web data --exclude cache --exclude 'logs/*.log' --dry-run
levelrail-cli backups volumes policy set web data --exclude cache --exclude 'logs/*.log'
levelrail-cli backups volumes policy set web data --clear-excludes
```

`--dry-run`, and **Check size** in the dialog, show the files and bytes each path covers right now, so a typo shows up as a path that matches nothing.

- A path is relative to the volume root: `cache` leaves out the `cache` folder at the top and everything in it, not `data/cache`.
- `*` is the only wildcard and matches within one folder name. `..`, `**`, quotes and shell characters are refused. Up to 50 paths of 256 characters each.
- The list applies to the next backup, full or incremental, on any server. A volume backed up as a single SQLite file ignores it.
- Each backup keeps the list it was taken with.

A restore replaces the whole volume, so anything a backup left out is gone after restoring it. Leave out only what the app can rebuild. Such a restore is refused with `409`, code `backup_excluded_paths` and the `excluded_paths` until you confirm it: tick the box in the restore dialog, pass `--accept-excluded` on the CLI, or send `"accept_excluded": true`. A whole-server data recovery never restores such a backup over a volume that already has files.

Snapshots taken before a template upgrade and project restore points ignore the list and hold the whole volume, so rolling back loses nothing. A manual backup does the same with `"include_excluded": true` in the API request.

## Backup recipes for template apps

Some catalog templates know how their data should be backed up. For an app installed from one of them, Levelrail offers a recipe per volume: folders the app can rebuild, commands to run before and after, whether to pause the app, and what to do after a restore.

| Template       | Volume                               | Leaves out                               | Consistency                                    |
| -------------- | ------------------------------------ | ---------------------------------------- | ---------------------------------------------- |
| Audiobookshelf | `audiobookshelf_config`              | Nothing                                  | Pause, for SQLite `absdatabase.sqlite`         |
| Audiobookshelf | `audiobookshelf_metadata`            | `cache`, `streams`, `logs`               | None needed                                    |
| Grafana        | `grafana_data`                       | Nothing                                  | Pause, for SQLite `grafana.db`                 |
| Home Assistant | `home_assistant_config`              | `tts`, `home-assistant.log*`             | Pause, for SQLite `home-assistant_v2.db`       |
| Immich         | `immich_upload_data`                 | Contents of `thumbs` and `encoded-video` | None needed. Back up its Postgres database too |
| Jellyfin       | `jellyfin_config`                    | `cache`, `log`                           | Pause, for SQLite `data/data/jellyfin.db`      |
| linkding       | `linkding_data`                      | Nothing                                  | Pause, for SQLite `db.sqlite3`                 |
| Navidrome      | `navidrome_data`                     | `cache`                                  | Pause, for SQLite `navidrome.db`               |
| Nextcloud      | `nextcloud_data` or `nextcloud_html` | `data/appdata_*/preview`                 | Maintenance mode on before, off after          |
| Vaultwarden    | `vaultwarden_data`                   | `icon_cache`                             | Pause, for SQLite `db.sqlite3`                 |

A recipe is never applied on its own. You see its paths and exact commands first, in one of these places:

- The app's volume backups: **Review recipe**, then **Use recipe** fills in the policy form. Nothing changes until you save.
- **Fix what is not ready** on the Backups page: tick the recipe next to the volume's new schedule.
- The CLI. Without `--apply` it only prints the recipe and a fingerprint:

```bash
levelrail-cli backups volumes recipe cloud nextcloud_data
levelrail-cli backups volumes recipe cloud nextcloud_data --apply FINGERPRINT
levelrail-cli backups protect --dry-run
levelrail-cli backups protect --recipe cloud/nextcloud_data=FINGERPRINT
```

- The commands run inside your app's container at every backup, so applying a recipe needs `write:sensitive` on that app. The fingerprint covers the exact result: if the recipe or your policy changed since you looked, nothing is saved and you review it again.
- Your own settings stay. Paths are added to your list, retention is untouched, and if you already set a hook, both of your hooks are kept and the recipe's commands are not used.
- The SQLite path in a recipe says which file the pause protects. It does not set the schedule's own SQLite path, which would back up only that file.
- A Nextcloud backup is taken in maintenance mode, so turn that mode off after a restore. Finish the Nextcloud setup before applying its recipe: the command fails until then, and a failing command stops the backup.

Over the API, `GET /api/v1/apps/{name}/volumes/{volume}/backup-policy` returns the `recipe` with a `proposed` policy to send back with `PUT`.

## Preview a volume restore

The restore dialog compares the backup with the current files before you confirm: how many files it would delete, overwrite and add, their size, and the names. It also names the paths the backup left out and how many current files there would be lost. The same from the CLI, which changes nothing:

```bash
levelrail-cli app-volume-backups restore web data --backup bkh_abc123 --dry-run
```

A file with the same type, size and modification time counts as unchanged. Empty folders are not listed. The app keeps running during the comparison, and the result says when files changed while it was reading. It reads the whole backup, so it shares the `backups.browse_max_concurrent` and `backups.browse_timeout` limits with browsing a backup, and refuses above `backup.volume_report_max_files` files. It needs the `read:sensitive` ability, like browsing the files.

## Retention

Besides the schedule's keep-last and age limits, a volume can keep the newest backup of each of the last N days, weeks and months:

```bash
levelrail-cli backups volumes policy set web data --retain-daily 7 --retain-weekly 4 --retain-monthly 6
```

Buckets count periods that actually have a backup, so a week with no backups does not shrink what is kept. The newest backup is never removed by retention. Pruning runs after each successful scheduled backup.

## Budgets

| Variable                             | Default | Effect                                                                                                            |
| ------------------------------------ | ------- | ----------------------------------------------------------------------------------------------------------------- |
| `APP_BACKUP_MAX_SIZE_MB`             | unset   | A volume archive larger than this fails the backup and is not retried.                                            |
| `APP_BACKUP_TIMEOUT_MINUTES`         | unset   | One backup, archive plus upload, is cancelled after this long.                                                    |
| `APP_BACKUP_HOOK_TIMEOUT_SECONDS`    | `60`    | Seeds `backup.hook_timeout_seconds`, the per-hook time limit, clamped by `APP_BACKUP_HOOK_MAX_SECONDS` (`600`).   |
| `APP_BACKUP_HOOK_MAX_OUTPUT_BYTES`   | `4096`  | Seeds `backup.hook_max_output_bytes`, the failing hook output kept after masking.                                 |
| `APP_BACKUP_HOOK_KILL_GRACE_SECONDS` | `5`     | Extra wait after a hook's limit for the in-container kill to end it, at least 2.                                  |
| `APP_BACKUP_UPLOAD_ATTEMPTS`         | `1`     | How many times a failed upload is retried from a fresh archive.                                                   |
| `APP_BACKUP_DRILL_INTERVAL_HOURS`    | `168`   | Seeds the `backups.drill_interval_hours` runtime setting. `0` disables.                                           |
| `APP_BACKUP_DRILL_RETENTION_DAYS`    | `90`    | Seeds `backups.drill_retention_days`: days of drill results kept, newest per resource always kept. `0` keeps all. |
| `APP_BACKUP_DRILL_TIMEOUT`           | `1h`    | Seeds `backups.drill_timeout`: cancels a scheduled drill that runs too long.                                      |
| `APP_BACKUP_DRILL_MEMORY_MB`         | `1024`  | Memory cap for a scratch database container. It also runs with no network.                                        |
| `APP_BACKUP_DRILL_CPU_MILLI`         | `1000`  | CPU cap for a scratch container, in thousandths of a core.                                                        |

Scratch containers are labelled, and any left by a crash are removed when the control plane starts.
| `APP_BACKUP_STALE_RUNNING_MINUTES` | `360` | A backup still "running" after this long is settled from the bucket. |

A live volume cannot be re-read from an offset, so a half-uploaded object is aborted and the volume is archived again rather than resumed. If the control plane stops mid-backup, a sweep finishes the row: an object that reached the bucket is checksummed and recorded as succeeded, a missing one is marked failed as interrupted.

## Bucket protection

**Check buckets** (or `levelrail-cli backups protection --refresh`) probes each backup target for object lock and versioning, and writes and deletes one small canary object to learn whether the key can delete. The result is also refreshed daily.

| Level     | Meaning                                                                           |
| --------- | --------------------------------------------------------------------------------- |
| Locked    | Object lock is on. A leaked key cannot erase backups inside the retention window. |
| Versioned | Versioning is on but not object lock. Old versions survive an overwrite.          |
| Open      | Neither. A leaked key or a bad script can delete or overwrite every backup.       |

Retention needs delete permission, so the key must be able to delete; object lock is what makes that safe. Backup object names include the backup ID, so a new backup never overwrites an old one.

### Design note: encrypting database dumps before upload

Volume backups are encrypted on the control plane. Database dumps are not yet, so the bucket sees plaintext SQL and the bucket provider is trusted with it. Planned shape, not built:

- Reuse the age recipient and identity that volume backups already use, so there is one key to escrow.
- Stream the dump through zstd and age before upload, and record the codec on the backup row so older plaintext dumps stay restorable.
- Drills and restores already decode by recorded codec, so the drill path needs no change beyond the decoder.
- Search and replay checks (trailer, table count) run after decryption, never on ciphertext.
- Needs its own security review: key rotation, and what happens to dumps encrypted with a retired key.

## What was tested

These ran against real Docker volumes and a real S3 compatible server (SeaweedFS), no fakes:

| Check                                                                                                                                           | Result                                                                                                                         |
| ----------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| Back up a volume with a uid 1234:5678 directory (750), a 640 file with a 2020 mtime and a symlink, delete the volume, restore into a new volume | Content hashes, owners, modes, mtime and symlink target identical; manifest digest identical                                   |
| Drill a healthy backup                                                                                                                          | Passes, scratch volume removed                                                                                                 |
| Flip one byte of the stored object                                                                                                              | Drill fails at restore, scratch volume removed                                                                                 |
| Truncate the stored object                                                                                                                      | Drill fails at the object check                                                                                                |
| Restore a truncated object over a live volume                                                                                                   | Refused, the live volume is untouched                                                                                          |
| Pre-backup hook, post-backup hook and pause                                                                                                     | Hooks ran inside the container, container not left paused, a failing pre-hook aborts the backup, and the post-hook always runs |
| Postgres dump drilled into a scratch Postgres                                                                                                   | Restores, two tables counted; a modified dump fails                                                                            |

Limits: SQL, Redis-family, MongoDB and ClickHouse drills count what was restored, they do not compare it with the live database. Object lock and versioning detection depends on the provider answering those API calls; a provider that does not shows as Open.

## Next steps

<CardGroup cols={2}>
<Card title="Backups and storage" href="/backups-and-storage">

Configure backup targets and retention policies.

</Card>
<Card title="Managing databases" href="/managing-databases">

Database backups, restore-as-new, and point-in-time recovery.

</Card>
</CardGroup>
