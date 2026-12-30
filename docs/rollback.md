---
title: "Rolling back the control plane"
description: "How to roll the control plane back to a previous release: what the dashboard shows and what you run on the server."
"og:url": "https://docs.levelrail.com/rollback"
---

"Rollback" means different things in Levelrail. This page covers rolling the control plane back to an earlier release (platform upgrade rollback). There are two other kinds:

- **App rollback (image):** put an older image back on one app, see [Roll back an app](/deploying-apps-deploy-and-roll-back#roll-back).
- **Config revert:** undo an env, scale, resources, domains or health change with `levelrail-cli apps changes <name>` to list revisions and `levelrail-cli apps revert <name> [--to N]` to return to one. It never touches database data, volumes or the image, and secret values are not restored from history. Env changes apply on the next restart or deploy.

## Rolling back an app and its databases

An older release can fail on a schema that a later migration changed. `levelrail-cli apps rollback` checks each linked database first and prints what needs attention on stderr. `GET /api/v1/apps/{name}/deploys/{deployId}/rollback-data` returns the same result from the last check.

| Verdict | Meaning |
| --- | --- |
| `none` | The schema was checked since the newest deploy and has not changed since that release. |
| `additive` | Only new tables, nullable or defaulted columns and plain indexes. |
| `breaking` | A table, column or view was removed or changed, a column became required, or a unique or check constraint was added. |
| `unknown` | It cannot be told: no schema history for the engine or for an external database, a stopped or unreadable database, one being read right now, no check since the newest deploy, history that starts after that release, a database no longer linked, or one you may not read. Never read this as safe. |

- Rolling back stays allowed. On a terminal a `breaking` result asks again. In scripts it only warns. With `--data-check` a `breaking` or `unknown` result, or a check that fails, stops the rollback until you add `--accept-schema-risk`.
- An automatic rollback (crash loop or SLO burn) still rolls back. When the stored history says the older release may break, the audit entry and a follow-up notification say so with counts only.
- Table and column names need `read:sensitive` and read access to the database. Without it the database shows as `unknown` with no name, verdict or recovery point. These are the same permissions the schema history page needs.
- `POST /api/v1/apps/{name}/deploys/{deployId}/rollback-data/refresh` reads the schema before answering. It needs `write` on the app and the same access to the database. A database checked in the last `APP_ROLLBACK_CHECK_MIN_SECONDS` (30) and since the newest deploy is not read again. The CLI uses it, and falls back to the last check when the token has no `write`.
- To put the data back, use the snapshot taken before the deploy (`apps rollback <name> --with-data`), point in time restore, or a backup.
- Schema history exists for managed PostgreSQL, MySQL and MariaDB.

## Which rollback command do I use?

| You want to | Command | Where it runs | Data |
| --- | --- | --- | --- |
| Put an older image back on one app | `levelrail-cli apps rollback <name>` (alias `levelrail-cli rollback <name>`) | Anywhere with the CLI | The control plane is untouched. |
| Preview a control plane rollback | `levelrail-cli upgrade --rollback-plan <version>` | Anywhere with the CLI | Read only. |
| Roll the control plane back to a release this host kept, binary only | `levelrail-cli upgrade --rollback <version> --yes`, or **Roll back now** in Settings > Updates | Anywhere with the CLI, applied on the host | Your data is untouched. |
| Undo one failed or unwanted upgrade attempt | `levelrail-cli upgrade rollback <attempt> --yes`, or `levelrail-cli updates restore-points restore <id> --yes` | Anywhere with the CLI, applied on the host | Restores the pre-upgrade restore point. See [Upgrade safely](/upgrade-safely#restore-points). |
| Roll back when the dashboard or CLI cannot do it, or the release is not kept on the host | `sudo levelrail rollback --to <version>` | On the server, as root | Binary only, unless the release is older than your database. |
| Go back to a release older than your database schema | `sudo levelrail rollback --to <version> --restore-backup <name> --confirm-data-loss <name>` | On the server, as root | Replaces the database. Everything written after the backup is lost. |

`levelrail-cli` is the remote client. `levelrail` is the control plane binary on the server. They are different programs. Find attempt ids with `levelrail-cli upgrade --attempts`.

Which one to pick:

1. Run `levelrail-cli upgrade --list --channel all` and read the verdict for the target release (see [What the verdict means](#what-the-verdict-means)).
2. If the verdict is "Safe: binary only", use `upgrade --rollback`. If the CLI says it cannot be applied remotely, it prints the host command to run.
3. If the verdict is "Needs a backup restore", use the host command with `--restore-backup`. Read the data loss warning first.
4. If the last upgrade just failed, use the attempt rollback or the restore point instead. The control plane normally restores the previous release by itself when the new one is not healthy.

Upgrading is the other direction: see [Upgrade safely](/upgrade-safely#which-upgrade-command-do-i-use).

## From the dashboard

Settings > Updates lists the last five releases for a channel (stable, beta, or
both), each with a compatibility verdict against your database. Pick one to see
exactly what a rollback would do. When the verdict is "Safe: binary only", the
release is kept on this host, the preflight passes and the control plane runs
as root under systemd, the plan shows a **Roll back now** button (root only,
type the version to confirm). The control plane hands the swap to a transient
host unit, because it cannot replace the binary it runs from; it takes a backup,
swaps, restarts and restores the previous release if the old one does not
become healthy. Anything that would restore a database backup stays a typed
host command, since it loses data.

## What the verdict means

| Verdict | Meaning |
| --- | --- |
| Safe: binary only | The release supports your database schema as it is. Only the program is replaced and your data is untouched. |
| Newer schema | The release is newer than your database and will migrate it forward on start. That is an upgrade. |
| Needs a backup restore | The release is older than your database schema and would refuse to start. The only way back restores a backup and permanently loses everything written after it. |
| Compatibility unknown | The release does not publish its schema version. An older program refuses a newer schema without touching data, and the previous release is restored automatically if it fails to start. |

## From the CLI

```sh
levelrail-cli upgrade --list --channel all
levelrail-cli upgrade --rollback-plan vX.Y.Z --json    # preview, changes nothing
levelrail-cli upgrade --rollback vX.Y.Z --yes          # apply, binary only
```

`--rollback` works only for a release the host kept and only when the plan allows it. Without `--yes` it prints the expected downtime and stops. Run `levelrail-cli upgrade -h` for every flag. These run with `levelrail-cli`. The commands under "Applying on the server" run with `levelrail`, and the retain step runs the installer script.

## Applying on the server

Releases your host kept (the last three it ran) roll back immediately, with no network needed:

```sh
sudo levelrail rollback --to vX.Y.Z --dry-run   # print the plan only
sudo levelrail rollback --to vX.Y.Z             # asks you to type the version
```

A release the host does not have is staged first, with checksum and signature
verification:

```sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo LEVELRAIL_VERSION=vX.Y.Z sh install.sh retain
```

The rollback takes a fresh backup, stops the service, swaps the binary, starts
it and waits for health and readiness. If the target is not healthy within
`--timeout` (default 90s), the previous release is put back automatically and
the command tells you so. Every attempt is written to the audit log.

### When a restore is required

```sh
sudo levelrail rollback --to vX.Y.Z \
  --restore-backup levelrail-20261009T020000Z.db \
  --confirm-data-loss levelrail-20261009T020000Z.db
```

The plan lists each local backup with its time and schema. Everything written
after the chosen backup is lost. Your current database is kept beside it as
`levelrail.db.before-rollback-<time>`. Without a service manager, pass
`--stop-cmd` and `--start-cmd`.

## After an upgrade or rollback

Settings > Updates > Verify runs the control plane's own health checks and
shows a pass or fail result with the failing checks listed.

## Troubleshooting

### Rollback command fails with "version not available locally"

**Likely cause:** The control plane does not have the target release cached locally. Only the last three releases it ran are kept.

**How to confirm:** Run `levelrail-cli upgrade --list` and check which versions are marked as available locally.

**Fix:** Use the curl command shown in the "Applying on the server" section to download and verify the release first, then run the rollback command again.

### Rollback times out waiting for health

**Likely cause:** The older release does not become healthy within the timeout (default 90 seconds), possibly due to slow disk or database checks.

**How to confirm:** Run the command and watch for a timeout message, or check the service logs with `journalctl -u levelrail -f`.

**Fix:** Rerun with `--timeout 300` for a longer wait, or check the logs for errors in the service startup. If the release is genuinely incompatible, the automatic rollback will put the previous version back in place.

### Database requires a restore but backups are missing

**Likely cause:** No local backups exist, or they are older than the database schema change.

**How to confirm:** Run `sudo levelrail rollback --to <version> --dry-run` to see the plan. It will list available backups or state that none are available.

**Fix:** If backups exist but are from before the schema change, restore from an S3 or other backup target using `levelrail-cli backups restore`. If no backups are available, upgrading again is safer than a forced restore.

### Still stuck

Check the audit log in Settings > Audit Log for details of the last rollback attempt, including any error messages. Or run `journalctl -u levelrail -n 100` on the server to see the service startup logs.
