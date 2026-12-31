---
title: "Upgrade safely"
description: "Upgrade a running Levelrail server with pre-flight checks, a data snapshot, a migration dry run and an automatic rollback if the new release is unhealthy."
"og:url": "https://docs.levelrail.com/upgrade-safely"
---

This is the runbook for moving a running server to a newer release. The self-update verifies the release, snapshots your data, tries the migrations on a copy, and puts the old binary and data back by itself when the new release does not become healthy.

## The short version

1. Preview: `levelrail-cli upgrade --plan` (changes nothing).
2. Back up: take a control plane snapshot and keep `master.key` somewhere safe.
3. Upgrade: `levelrail-cli upgrade --apply`, or `sudo levelrail self-upgrade --to vX.Y.Z` on the server.
4. Verify: `upgrade --apply` [names what stopped working](#what-is-checked-after-the-upgrade). After other upgrade paths, run `levelrail-cli doctor` and open the dashboard.
5. Go back: the upgrade rolls back by itself if the new release is not healthy. For a manual rollback see [Rolling back the control plane](/rollback#which-rollback-command-do-i-use).

The rest of this page explains each step.

## Before you start

1. Open Settings > Updates, or run `levelrail-cli upgrade --plan`. Read the breaking changes between your version and the target. Ones that need acknowledgement block the upgrade until you tick them (dashboard) or pass their ids with `--ack-breaking`.
2. Check the preflight card or `levelrail-cli upgrade`: release signature published, Docker Engine not on the known-bad list, free disk (the computed need; `APP_UPGRADE_MIN_FREE_BYTES`, in bytes, raises the floor when set and has no default), a recent [control plane backup](/control-plane-backup).
3. Make sure the master key is backed up somewhere safe. A snapshot never contains it.

## Which upgrade command do I use?

| You want to | Command | Where it runs |
| --- | --- | --- |
| See if you are behind and run the checks | `levelrail-cli upgrade` | Anywhere with the CLI. Takes a backup and prints the upgrade command. Never upgrades. |
| See what an upgrade would change | `levelrail-cli upgrade --plan` (same as `--dry-run`) | Anywhere with the CLI. Changes nothing. |
| Upgrade now, with automatic rollback | `levelrail-cli upgrade --apply`, or **Upgrade now** in Settings > Updates | Anywhere with the CLI, applied on the host. |
| Upgrade at a set time | `levelrail-cli upgrade schedule --at TIME` | Anywhere with the CLI. |
| Apply safe patch releases on their own | `levelrail-cli upgrade auto set` | Anywhere with the CLI. On by default (any eligible release, 03:00 UTC window) until you save a policy. |
| Upgrade from the server shell | `sudo levelrail self-upgrade --to vX.Y.Z` | On the server, as root. |
| Update only the CLI on your laptop | `levelrail-cli update` | Your machine. |
| Install or reinstall with the install script | `install.sh`, see [Installing](/installing) | On the server, as root. |
| Go back after a failed upgrade | See [Rolling back the control plane](/rollback#which-rollback-command-do-i-use) | |

`levelrail-cli` is the remote client. `levelrail` is the control plane binary on the server.

## Preview an upgrade without changing anything

`levelrail-cli upgrade --dry-run` (the same as `--plan`, and `sudo levelrail self-upgrade --to vX.Y.Z --dry-run` on the host) prints, then exits:

- current and target version, and the breaking changes between them;
- the database schema now and after the upgrade, and how many migrations will run;
- whether the data directory has room for the backup, the restore point, the migration trial copy and the new binary (the estimate never drops below `APP_UPGRADE_MIN_FREE_BYTES` when you set it);
- the restart: the control plane stops and starts once, app containers keep running and agents reconnect. The estimate is 15 seconds, or `APP_UPGRADE_EST_DOWNTIME_SECONDS`;
- the backup that is taken first and the command that restores it.

The same facts are in `GET /api/v1/updates/self-upgrade/plan` (`disk`, `downtime_seconds`, `restart_behaviour`, `backup`, `pending_migrations`, `target_schema_version`).

## One go or no go verdict

`levelrail-cli upgrade --check` takes no backup and changes nothing. It lists what blocks the upgrade in the order to clear it (free disk for the restore point, newest control plane backup, migration plan, Docker version), the exact command for each, and one last line: `go` or `no go`. It exits 1 on no go. The same list and verdict are in the dashboard preflight card and in `GET /api/v1/updates/preflight` (`blockers`, `verdict`, `verdict_line`).

## Gate a script on readiness

`levelrail-cli upgrade check [--json]` reports whether the control plane can be upgraded now: the preflight blockers (stale backup, disk, signature, Docker), whether the plan can be applied, and, as a warning, node agents that are behind the control plane (they catch up after the upgrade). It extends `upgrade --check` with the plan and agent checks and changes nothing. Exit code 0 means ready, 1 means blocked, 3 or 4 mean the API could not be read. With `--json` the output is `{"ready": bool, "blockers": [{"code", "message", "fix"}], "warnings": [...]}`.

```bash
levelrail-cli upgrade check --json >/dev/null && levelrail-cli upgrade --apply
```

## The backup before every upgrade

Every real upgrade takes a control plane backup first and keeps it as the restore point. If the backup fails, the upgrade is refused and nothing changes. `levelrail-cli upgrade --apply` also refuses when the disk check says there is not enough space. Add `--free-space` to see the unused images and build cache, remove them after confirmation (or with `--yes`) and upgrade if that makes room; volumes and containers are not touched. To go on without room instead, add `--skip-backup` (CLI, or `sudo levelrail self-upgrade --skip-backup`): the binary still rolls back automatically, but the database cannot be restored and the migration trial is skipped. To restore a backup by hand:

```bash
sudo systemctl stop levelrail
sudo levelrail restore-db <data dir>/control-plane-backups/<backup file>
sudo systemctl start levelrail
```

Verified: the restore point and the pre migration snapshot were taken on a real test server during two upgrades on 2026-12-12. Not verified on a real host: the automatic restore after a failed verification (harness only) and a systemd restart with agent reconnection. See [Feature status](/feature-status).

The upgrade prints the exact backup file name. `levelrail-cli upgrade` (no flags) also takes a backup, prints how to restore it and exits non-zero if the backup fails, unless you pass `--skip-backup`.

## Upgrading from 2.1.0, 2.1.1 or 2.1.2

These versions can refuse every upgrade with `the restored copy differs from the backup file`. The fault is in the restore check of the installed version, so a newer release cannot fix it from inside. Nothing is changed when it happens.

1. Copy the data directory somewhere safe.
2. Turn off **Verify the pre-upgrade backup** (setting `upgrade.verify_backup`).
3. Upgrade once. The backup is still taken and kept as the restore point.
4. When the new version is healthy, turn the check back on.

## Upgrading to 2.1.6

Database migrations only add. Check these before you upgrade:

- `volumes rm` needs `--yes` when it is not run in a terminal. Other commands that ask y/N also refuse an answer from a pipe, so add `--yes` in scripts.
- `apps git-source deploy` now waits for the deploy, and failed CLI commands exit non-zero. See [Changes for scripts](#changes-for-scripts).
- DNS and ping monitors refuse hostnames that resolve to internal addresses. The default accepted status range for HTTP monitors is `200-399`.
- The `vm` commands are on by default. `APP_VM_ENABLED=off` turns them off. `APP_VM_EXPERIMENTAL` now only controls the build node.
- Restore and delete approvals filed before the upgrade are refused with 409. File them again.
- Agent tokens are now held for approval on six more routes: saving, editing and planning in the time machine, queue retry, policy exceptions and client certificates.

## Changes for scripts

`levelrail-cli volumes rm` now asks before it destroys a volume. Scripts and CI jobs must add `--yes`, or the command refuses and removes nothing.

These commands now exit 1 when part of the work failed, where they exited 0 before: `apps projects start`, `stop` and `restart`, preview group `teardown`, `environments promote --approve-batch`, `certs digest test`, `system-prune` and `volumes-orphaned-cleanup`.

These commands now honor `--json` and `--output`, so stdout holds one structured result (and errors are reported as JSON) where it held text before: `volumes rm`, `apps secrets set`, `delete`, `build-time`, `lock`, `expiry`, `rotation set`, `rotation rotate`, `rotation replace` and `rotation remove`, `apps integrations remove`, `shared-env set`, `delete` and `rotate`, and `apps env export`. Follow-up notes, such as the restart hint, go to stderr. `apps env export --format json` prints the same output as before.

`apps git-source deploy` and `apps git-source set --deploy` now wait for the deploy and exit with its result: 0 when healthy, non-zero when the deploy failed, was canceled, superseded or blocked, or timed out (`--timeout`, default 10m). Add `--wait=false` to keep the old behaviour. When waiting, `git-source deploy --json` prints the deploy result (`app`, `deploy_id`, `status`, `deploy`) where it printed `app`, `branch` and `started`, and `git-source set --deploy --json` adds a `deploy` field (or `deploy_error`) to the git source. `set --deploy` with only build flags now deploys, where it skipped the deploy before.

`apps git-source compose-deploy --wait` now waits until every service is running, not only until the compose file is applied, and exits 5 when a service fails, is stopped or times out (`--timeout`, default 5m). Its `--json` output is now `{"result": ..., "wait": [...]}`. `apps deploy-compose`, `compose rollback`, `stack rollback`, `apps deploy-spec` and `apps create` gained an opt-in `--wait`; without it their output and exit codes are unchanged.

The API now returns an error where it treated unreadable data as empty:

- `nodes list -l` (`GET /api/v1/nodes` with a label selector) fails when node labels cannot be read.
- Choosing a deploy target and scaling in nodes fail when labels, pools or workload counts cannot be read.
- The app incident timeline fails when any of its sources cannot be read.

`app-volume-backups trigger`, `apps backups run` and `pitr base-backups trigger` no longer need `--target` when exactly one backup target exists: they use it and name it on stderr, where they exited with a usage error before. With none or several they still fail.

The `command` of attention items for a paused monitor, paused backup schedule, disabled scheduled task, failing bucket webhook, failing sleep schedule and new errors after a deploy is now `attention fix <id>`.

Every `levelrail-cli` command that saves a schedule now prints a `schedule:` line with the zone and next run on stderr, for a cron expression as well as for words. stdout and `--json` output are unchanged.

`apps domains add`, `remove` and `diagnose`, `apps create --domain` and the create wizard keep only the hostname of a pasted URL and name it on stderr, where the server rejected the value before. The API still rejects it, and its error now names the hostname to use.

## Where it lives on the host

From the host, `levelrail-cli upgrade` is the entry point: it runs the preflight and shows the upgrade command, `--dry-run` previews it and `--apply` runs it. `install.sh upgrade` remains the minimal path that only swaps the binary.

## Fix a blocked check

Every check that blocks an upgrade says what it protects and carries its own fix. The Version card on Settings > Updates lists only the blockers, so you can clear them without leaving it.

| Check | What it protects | Fix |
| --- | --- | --- |
| Recent control plane backup | A restore point for a failed migration. Blocks when the newest backup is older than `APP_UPGRADE_MAX_BACKUP_AGE` (26h default, shown in the message) or none exists. | **Back up now** takes a control plane backup, waits, and re-evaluates the check. CLI: `levelrail-cli upgrade backup-now`. |
| Release checksums and signature | That the binary is the one the project published. | A release younger than `APP_UPGRADE_RELEASE_SETTLE` (1h default) that is missing `checksums.txt` or its signature is still being published: it shows as Waiting, not as a failure, and **Re-check** clears it once the assets land. An older release missing them is a hard block until a fixed release ships. |
| Compatible with your database | That you are never offered a release older than your database, which would refuse to start. The release publishes its schema version in `release-manifest.json`, covered by the signed `checksums.txt`; the server fetches that small file (64 KiB cap, GitHub only), verifies it, and compares it with your database. | An older release is blocked, is not offered as an upgrade, and says: `target release is older than your database and cannot open it: database is at schema N, vX supports M`. Stay on your current version, or use **Roll back** (it scrolls to Release history) to go to an older release on purpose. A release that publishes no manifest shows as unknown and is checked after download instead. CLI: `levelrail-cli upgrade` prints the same check. |
| Docker Engine version | Not restarting your apps on an engine release with a known bug. | Update Docker on the host, then **Re-check**. |
| Free disk space | Room for the new binary and a snapshot. | Free space, then **Re-check**. |
| Release signature verification | The server can check the release signature itself. It needs one download of Sigstore trust data, which starts automatically and is then saved for offline use. | Nothing to install. While it downloads you see a retry note; use **Re-check** if you are waiting. |
| Release signature pin | That a release with its signature stripped is not accepted, once this host has verified a signed one. | Not pinned yet: a note that the next upgrade verifies and pins. Pinned: blocks when the release publishes no signature, or the Sigstore trust data has never been downloaded. See [Signature pin](#signature-pin). |

Database backups of your own databases are not part of this gate: the upgrade replaces the control plane program and its database, not your data volumes.

## Run it

Dashboard: Settings > Updates > the Version card. When the checks pass, **Upgrade to vX.Y.Z now** opens a summary of the breaking changes to acknowledge, the backup that will be taken and the rollback behaviour. Confirming starts the upgrade, shows its steps live, and reloads the page once the new release answers.

CLI:

```bash
levelrail-cli upgrade --apply [--version vX.Y.Z] [--ack-breaking ID,ID]
```

On the host, as root (the dashboard and CLI call this for you through a transient systemd unit, so stopping the control plane does not stop the upgrade):

```bash
sudo levelrail self-upgrade --to vX.Y.Z [--ack ID,ID] [--timeout 90s]
sudo levelrail self-upgrade --to vX.Y.Z --dry-run     # plan and breaking changes only
```

If the control plane does not run as root or systemd is not the init system, the dashboard and CLI show the exact host command instead of running it.

### One upgrade at a time

The server decides whether an upgrade is running, so a reload, another tab or the CLI all see the same answer. While one runs, every page shows a slim bar ("Upgrading to vX.Y.Z, step 3 of 6"), and the Updates page shows the live stages instead of the Upgrade button. If the control plane restarts mid-upgrade the bar says it is reconnecting and carries on once the new release answers. Starting a second upgrade is refused with `409` and the running attempt id.

When the attempt finishes, the Updates page keeps a compact result card: "Upgraded from vA to vB at TIME, verification passed" with a link to the release notes and **View attempt details** for the stage timeline. A failed attempt shows the reason with the Fix, Retry and Roll back actions. Dismissing the card is remembered in this browser. A one-time notification appears on the next page load, and the Inbox gets an "Upgrade to vB succeeded" item that you can archive like other resolved items. No email is sent for this.

```bash
levelrail-cli upgrade status    # prints the running attempt and the last finished one
```

The same data is at `GET /api/v1/updates/self-upgrade/status`.

### Watching an upgrade

While an upgrade runs, a progress bar sits above every page for root users, and the Updates item in the sidebar shows a progress ring. Open **Settings > Updates** for the pipeline view:

- Five stages: Prepare, Validate, Protect, Switch and Confirm. Click a stage to see each step with its start time, duration and log lines.
- The control plane restarts during Switch. The bar and page show "Restarting the control plane, reconnecting..." and settle on the real result when it answers.
- If the new release is not healthy, the failed stage is shown in red with the error and a "Rolled back to vX, your data is intact" notice.
- Animations respect your reduced motion setting.

### What is checked after the upgrade

When a watched `levelrail-cli upgrade --apply` succeeds, the CLI checks apps, domains, certificates and backups and prints one row for each:

```text
after the upgrade:
  apps          FAIL         1 of 6 app(s) that were healthy before the upgrade are not now
    web: Attention needed (was Healthy)
      run: levelrail-cli apps diagnose web
  domains       ok           all domains resolve
  certificates  warn         1 certificate expires soon
  backups       not checked  could not read the check: ...
```

- App status and the server's checks are also read before the upgrade starts. An app or check that was already failing is shown as such and does not count against the upgrade.
- Apps may still be starting. The CLI watches for at least 30 seconds and at most 2 minutes before it calls one broken. An app that fell asleep because it was idle is not broken.
- `not checked` means the result could not be read or the server skipped the check. It never means ok. A check that was also skipped before the upgrade (for example nothing is configured for it) does not affect the exit code.

The exit code is 0 only when the upgrade succeeded, nothing newly failed and nothing that could be checked before is now unreadable. It is 1 when something newly failed or could not be checked, and also when the upgrade was rolled back. To tell them apart in a script, use `--json`: `outcome` is the upgrade's own result and `post_upgrade.ok` is the check's (`post_upgrade` is only there after a successful upgrade). With `--no-wait` nothing is checked. The server's own checks are also available on their own with `levelrail-cli upgrade smoke-status`.

## The Updates page

Settings > Updates shows the running version and the available release at the top. Below it are panels for automatic updates, safety checks, upgrade history and restore points, plus announcements. **Details** on a panel opens the longer view. When you are more than one release behind, a panel also lists what changed since your version.

The automatic updates panel has an on and off switch. Its schedule has a start time, length, days and time zone.

### Time zone of the update window

The window is read in the time zone saved for the server, so it is the same for everyone who signs in. While the server still runs the default UTC window and your browser is in another zone, the page offers to keep the same hour in your zone. The setup guide also has a **Time zone** step that sets the zone and hour. Only someone who may change the upgrade policy (root) sees these.

## Running work

An upgrade restarts the control plane, so anything it is doing at that moment ends: volume moves, restores, database copies, backups, data imports and major database upgrades. While one of these runs, the preflight shows a **Running work** check.

On Settings > Updates you have two choices:

- **Upgrade when it is done**: the server waits and starts the upgrade itself to the version you confirmed. You can close the page. It gives up without upgrading after `upgrade.idle_wait_limit` (6 hours), and you can cancel it like any scheduled upgrade.
- **Upgrade anyway**: for a release that cannot wait. It names what is cut off first. Work that starts after you confirm asks you again.

```bash
levelrail-cli upgrade --when-idle
levelrail-cli upgrade --apply --anyway
levelrail-cli upgrade schedule cancel
```

Scheduled and automatic upgrades wait the same way, inside their window, and report the reason if the window ends first. The check runs again after the pre-upgrade backup.

Server moves go on after a restart, so they are listed and do not hold the upgrade. A row left marked as running by a crash does not block: rows from an earlier run of the server are ignored where a restart does not close them, and any row older than `upgrade.running_work_max_age` (24 hours) is ignored.

A rollback, a restore point restore and `levelrail self-upgrade` run directly on the host do not look at running work.

## Schedule an upgrade

Pick a time when nobody is deploying. Settings > Updates > **Schedule upgrade**, or:

```bash
levelrail-cli upgrade schedule --at "2026-10-12 03:00" --timezone Europe/Berlin
levelrail-cli upgrade schedule --window            # next maintenance window
levelrail-cli upgrade schedule show
levelrail-cli upgrade schedule cancel
```

The time is read in the server's time zone unless you name one, and the dashboard shows that zone next to the picker. There is at most one schedule at a time; `--replace` (the dashboard's Reschedule) swaps a pending one. `--window` uses the automatic upgrade window if you set one, otherwise the next enabled alert maintenance window that covers everything.

What the scheduler does at the scheduled time, from persisted state, so a control plane restart before then loses nothing:

1. Checks again that the target is still a release on the configured channel and that no new breaking change appeared since you scheduled it.
2. Re-runs the preflight. If only the backup blocks, it takes one and re-checks.
3. If any check still fails it does not apply. It records why, raises an attention item and an alert on your notification channels, and retries every `APP_UPGRADE_RETRY_INTERVAL` (2m) until the grace period (`APP_UPGRADE_SCHEDULE_GRACE`, 2h; for a window, the window's end). After that the schedule is marked missed and you are alerted once.
4. If they pass it takes a fresh backup, marks the schedule running, and starts the same engine as Upgrade now. The attempt is recorded with initiator `schedule:<id>`; the schedule becomes applied, or failed when the engine rolled back.

The schedule is marked running before the engine starts, so a crash in between is reported as "did not start" and is never applied twice. A cancel racing a fire resolves to exactly one winner.

Refused at scheduling time: a time in the past or more than `APP_UPGRADE_SCHEDULE_MAX_AHEAD` (90d) away, a target that is not newer or not on the channel, unreadable release notes, unacknowledged breaking changes, and a major version jump without `--ack-major`.

## Automatic upgrades

A server that runs as a container never upgrades itself until you save a policy, and never when its image is pinned to one version (the status says so). On a host install, automatic upgrades are on by default until a policy is saved: mode `any`, a nightly window at 03:00 UTC lasting 2 hours, and a minimum release age of 3 days. `levelrail-cli upgrade auto get` shows `source: default (no policy saved yet)` until you save one. Majors, releases with breaking changes that need acknowledgement, and releases younger than 3 days are held, never applied. To turn it off, run `levelrail-cli upgrade auto set --mode off` (or use Settings > Updates > **Automatic upgrades**); a saved choice, including off, always wins. To ship a fleet with it off, set `APP_UPGRADE_AUTO_DEFAULT_MODE=off` on the control plane. Change it in Settings > Updates > **Automatic upgrades**, or:

```bash
levelrail-cli upgrade auto set --mode patch --window-cron "0 3 * * *" --window-duration 2h --timezone UTC --min-age-days 3
levelrail-cli upgrade auto get
levelrail-cli upgrade auto set --pause        # keep the policy, apply nothing
```

| Mode | Applies |
| --- | --- |
| `off` | Nothing. The control plane upgrades only when you start or schedule an upgrade. |
| `patch` | A newer release of the running minor version (v0.5.0 to v0.5.2). |
| `any` | Any newer release on the configured channel, except a major version jump. |

Automatic upgrades apply only releases that need no human to read the notes first. A release is held, and the reason is shown on the page and sent to your channels, when it has a breaking change that needs acknowledgement, when its notes cannot be fetched, when it is a new major version, or when it is younger than the minimum release age. A release whose automatic attempt failed is not retried automatically. Each qualifying release becomes a normal schedule in the next window, so it goes through the same fire-time checks, backup and rollback as everything above, and pausing or switching off cancels a pending automatic schedule.

## Who can schedule and automate upgrades

Scheduling and the policy are root-only (a root session or a root-ability token), and every change is written to the audit log, as are the scheduler's own actions. A leaked root token could already start an upgrade immediately with `POST /api/v1/updates/self-upgrade`, so scheduling adds no new capability: it only delays when that action happens, and it can be cancelled until it starts. What the policy does add is that a root token can opt a server into applying future releases on its own. The targets are constrained to releases published by the configured repository and verified by the engine (checksum, and signature when `cosign` is installed), breaking changes and major jumps are never applied unattended, and `APP_UPGRADE_*` environment variables, which only the host operator controls, set the bounds. Keep the policy off, or paused, on a server where you want every upgrade to be a decision.

## What the upgrade does, step by step

| Step | What it does | If it fails |
| --- | --- | --- |
| guard | Rejects an older or identical target and any unacknowledged breaking change | Refused, nothing changed |
| download | Fetches the binary, `checksums.txt` and the signature bundle over HTTPS (size capped) | Nothing changed |
| verify checksum | SHA-256 of the binary against `checksums.txt` | Refused, nothing changed |
| verify signature | keyless Sigstore check of `checksums.txt`, done inside the server (`--verify auto` skips when the bundle or the trust data is missing until this host is [pinned](#signature-pin), then fails closed; `require` fails closed, `off` skips) | Refused, nothing changed |
| probe | Runs the new binary's `version --json` in an isolated scratch directory and checks the version and that its schema is not older than your database | Refused, nothing changed |
| backup | Snapshots the database (`VACUUM INTO`, integrity checked), test-restores it and keeps a copy of the running binary, the unit file and the key files | No usable copy after a second try: nothing changed. Only the test restore fails: continues with a warning |
| migration dry run | Applies the new release's migrations to a copy of the snapshot with the new binary | A migration that fails: nothing changed, the old version keeps running. A test that runs out of time is repeated once with twice the limit, then the upgrade stops and can be retried. A test that could not run: continues with a warning |
| stop, swap, start | Stops the service, replaces the binary atomically, starts it | Automatic rollback |
| health | Verifies within the window (`APP_UPGRADE_VERIFY_WINDOW`, 3 minutes by default): `/readyz` passes with the reconcile loop running, the database is at the new release's schema head, and agents that were connected before the upgrade have reconnected | Automatic rollback. Only agents missing: continues with a warning, unless none came back and the server does not accept agent connections |

Warnings are shown on the result card at Settings > Updates, in the step timeline and in the audit log. A temporary refusal, such as signature data that cannot be reached, is tried again during the upgrade and then offers Retry.

Nothing on the host changes before the stop step. Everything before it is safe to interrupt.

## Automatic rollback

If a step after the stop fails, or verification does not pass within `--timeout` (the verify window, 3 minutes by default):

- the previous binary is restored byte for byte and started;
- if the new release already migrated the database, the pre-upgrade snapshot is put back and the database written by the failed run is kept beside it (`levelrail.db.before-rollback-<timestamp>`);
- if the schema did not change, the database is left alone, so nothing written meanwhile is lost.

The attempt is recorded as `rolled_back` with its step timeline, visible at Settings > Updates and with `levelrail-cli upgrade --attempts`.

What is not kept: data the control plane wrote since the pre-upgrade snapshot, only when the schema changed. The attempt records how many minutes of changes that was (shown on the attempt and in `upgrade --attempts`), so nothing is lost silently. App containers keep running throughout.

If the rollback itself fails, the attempt is `failed` and the message names the previous binary (`<binary>.prev`) and the snapshot, so a person can finish the job by hand with `restore-snapshot`.

## Restore points

Before every upgrade a restore point is kept under `<data dir>/restore-points`: a consistent database copy, the running binary and the service unit file (files are mode 0600). The newest `APP_UPGRADE_RESTORE_POINTS` points (3 by default) are kept within `APP_UPGRADE_RESTORE_POINTS_MAX_MB` (2048 by default); the oldest are pruned first and the newest always stays.

Settings > Updates lists them under the rollback section with a **Restore** button, and the CLI has `levelrail-cli updates restore-points list` and `levelrail-cli updates restore-points restore <id> --yes`. Restoring puts back the binary and unit file, and the database only when it was migrated past the restore point; the result says how many minutes of changes that discards. It is root only, audited, and refuses while an upgrade is running. On the host: `sudo <binary> restore-point --id <id>`.

## Breaking defaults

Some behaviour became stricter. Where an override exists, a deployment that relied on the old behavior can keep it until it is ready. Nothing is opted in for you.

| Default | Was | Is now | Keep the old behavior, or fix |
| --- | --- | --- | --- |
| Agent enrollment without a CSR | accepted: the control plane generated the agent's key | refused for good: the agent must be upgraded. Nodes holding a control-plane key show "re-enroll required" and are not renewed. | None. Upgrade the agent, then Re-enroll the node. |
| Dashboard listener (`APP_HTTP_ADDR`) | `:8080`, all interfaces | `127.0.0.1:8080` only for a bare binary outside a container whose `APP_DASHBOARD_URL` is an `https://` URL; `:8080` everywhere else, with a one-time warning when it is reachable beyond this host | `APP_HTTP_ADDR=:8080` |
| DNS monitors | passed when the name resolved to any address | a name that resolves only to internal addresses reports `blocked_address`: the monitor goes down, alerts and shows on the status page. The dashboard lists each one under needs attention. | For private network names, set `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS=true` on the control plane and restart. It applies to all guarded outbound targets, not only this monitor. Loopback and link local stay refused. |
| Fork previews deployed by an earlier release | kept running | stopped at the first start; the preview list says why | Redeploy the preview or push a commit. |
| `levelrail-cli upgrade rollback` | ran without confirmation | needs `--yes` | Add `--yes`, including in scripts. |
| Alert rules with an action | a write token could change when the action fires | needs the deploy ability on the app, or root for a server wide rule or cleanup | Make the change with a token or user that has that ability. |
| Non-root deploy that adds host mounts to an app whose variables choose what it runs | accepted | refused | A user with the root ability runs one deploy with the spec. |
| Compose apply to a server whose disk is critical | accepted | answers 507 and names the server | Free disk space or grow the disk, then apply again. |

`install.sh` and the container image set `APP_HTTP_ADDR` themselves, so neither changes. After upgrading, `levelrail-cli doctor` shows the guard mode and any request it denied.

## What survives an upgrade

| Item | After the upgrade |
| --- | --- |
| Apps, databases, domains, secrets, settings | Kept, migrated in place |
| Passwords, passkeys, second factors | Kept, sign in as before |
| API tokens (CLI, CI, MCP configs, automations) | Kept: the same token string keeps working with the same abilities, expiry, name and last-used time |
| Revoked or expired API tokens | Stay unusable, never revived |
| Browser sessions | Ended: sign in again |

API tokens from before the built-in auth library (releases up to 0.2.0-beta.18) are imported on the first start of the new release, keeping their stored hash, so nothing has to be re-issued. Any token the start-up import missed is imported the first time it is used. Abilities are copied one to one and never widened; a token whose owner no longer holds an ability loses it, as for any token. Tokens that are revoked, expired, belong to a deleted user or carry an unknown ability are skipped. Each import writes an audit log entry (`api_token.legacy_migrated`) that names the token id, never the secret.

The journal shows `legacy tokens migrated migrated=N skipped=M` after the first start, and `levelrail-cli doctor` (or Settings > System status) has a **Pre-upgrade API tokens** check with the same counts. It warns if any owned token is still waiting to be imported.

Browser sessions before 0.2.0-beta.19 lived only in the control plane's memory, so there is nothing to carry over (a restart of those releases signed everyone out too). After the upgrade, an open dashboard goes to the sign-in page with a note that the session ended. Sign in again; your password, passkeys and second factors still work.

## The upgrade was interrupted

An SSH drop or a power cut can end the host command mid-way. The journal in `<data dir>/self-upgrade/` records every step. The next upgrade refuses to start while an attempt is unfinished and tells you to run:

```bash
sudo levelrail self-upgrade --recover
```

Recovery closes an attempt that never stopped the service as failed (nothing to undo), rolls back one that stopped or swapped the binary, and confirms one whose health check had already passed.

## CLI update notices

The CLI prints at most one line when a newer release is known, using the result of its last update check (no network call for the notice itself). `levelrail-cli doctor` also shows the cached state as `CLI x, latest y, checked Nh ago`, and the same values in `--json` under `cli_update`. Two environment variables tune the notices:

| Variable | Default | Effect |
| --- | --- | --- |
| `LEVELRAIL_CLI_UPDATE_NOTICES` | on | Set to `off`, `0`, `false` or `no` to silence the notice. It seeds the `cli.update_notices` setting. |
| `LEVELRAIL_CLI_UPDATE_NOTICE_HOURS` | `24` | Hours a shown notice stays quiet before it can print again. |

## Signature pin

The first verified release signature writes `<data dir>/release-signature.pin`. After that every upgrade, from the dashboard, `levelrail-cli upgrade --apply`, `sudo levelrail self-upgrade` or `install.sh upgrade`, requires a valid signature: a missing bundle (an unsigned or pre-signing release, including a downgrade to one) or Sigstore trust data that cannot be loaded is refused with the reason and the way out. A bad signature is always refused, pinned or not.

`levelrail-cli doctor` (check `signature_pin`) warns while the host is not pinned, and Settings > Updates notes it. Upgrading once verifies the signature and pins the host.

To get past a pinned refusal on purpose, both of these are logged:

```bash
sudo levelrail self-upgrade --to v1.2.3 --verify off   # this run only, the pin stays
sudo levelrail self-upgrade --unpin-signature          # forget the pin
```

## A binary older than the database

Migrations only go forward. A binary whose newest migration is older than the database refuses to start, exits with status 78 and prints:

- its own version and schema, and the database schema and the release that last ran on it;
- the exact command to install that release or newer;
- how to list restore points if you really must run the older binary.

The Updates page and `levelrail-cli upgrade` catch this before you click: see the Compatible with your database check above.

Nothing is modified. The installer's unit sets `RestartPreventExitStatus=78 79` so systemd does not restart-loop it (79 means a skipped release must run first). Containers should use `restart: on-failure:3`.

## Release notes metadata

Breaking changes are read from each release's notes. A release author can declare them explicitly with a comment anywhere in the body:

```
<!-- levelrail-upgrade: {"breaking":[{"id":"ingress-ports","summary":"Ingress ports move to 8088/8443 when 80/443 are taken","ack":true}]} -->
```

`ack` defaults to true. Without the comment, every bullet under a heading named "Breaking changes" (including release-please's "BREAKING CHANGES" section) counts and requires acknowledgement. When the notes cannot be fetched the dashboard refuses to start the upgrade and the host command asks for `--skip-notes-check`.

## Channels and the edge channel

Settings > Updates shows the active channel on the Version card with a one-line description, and the same descriptions sit under the channel picker.

| Channel | What it follows | How it installs |
| --- | --- | --- |
| Stable | The latest non-prerelease GitHub release | Signed binary, checksums and signature verified |
| Beta | The newest pre-release | Signed binary, checksums and signature verified |
| Edge | The newest commit on `main`, shipped as the moving `edge` container image tag | Pull the image and recreate the container |

Edge is not a GitHub release. It has no binaries, no `checksums.txt` and no signature, so the "Release checksums and signature" preflight check is shown as not applicable instead of blocking, and the card says so. The version shows as `main-<short sha>` and links to the commit.

What edge means for your install:

- If the control plane runs as a container, the preflight card shows the exact image (`ghcr.io/<owner>/<name>:edge`) with the `docker pull` command and the compose pull and recreate command. `levelrail-cli upgrade` prints the same.
- If it runs as a host binary under systemd, edge is not installable that way. The card offers one-click buttons to move the channel to Beta or Stable (`levelrail-cli settings updates set --channel beta` does the same).

Self-upgrade (`--apply`, and the dashboard Upgrade button) only ever applies a release tag, so it refuses a `main-<sha>` target. The same holds for the rest of this page on the edge channel:

- Upgrade now and Schedule upgrade are hidden. The Version card shows the pull guidance instead. A schedule request for an edge target is refused with a 409 that says edge builds are container images.
- Automatic upgrades cannot be turned on. The policy is refused while the channel is edge, and a policy that was already on records "held: edge builds are container images" instead of scheduling anything.
- A schedule created earlier is re-checked at fire time. If its target turns out to be an edge image it is marked failed and nothing is applied.
- A stable or beta release that is still being published shows as Waiting with a Re-check button. Only edge reports checks as Not applicable.

## Mirrors and air-gapped hosts

`LEVELRAIL_RELEASE_BASE_URL` points the download at an https mirror laid out like GitHub release downloads (`<base>/<tag>/<asset>`). `LEVELRAIL_INSECURE_MIRROR=1` allows plain http for a local test mirror. Use `--skip-notes-check` when GitHub's API is unreachable.

### Learning the newest tag from a mirror

When both the releases API and github.com are blocked, set `updates.fallback_release_base_url` and publish a small `latest.json` at the root of that mirror (`<base>/latest.json`, https only, at most 64 KiB, read within 10 seconds, redirects stay on the mirror host):

```json
{
  "tag": "v1.5.8",
  "published_at": "2026-11-18T10:00:00Z",
  "beta": { "tag": "v1.6.0-beta.2" },
  "edge": { "tag": "main-abc1234" }
}
```

`tag` is the newest stable release and is the only required field. `published_at` is optional RFC 3339 time. `beta` and `edge` are optional and serve those channels; a stable tag in `beta`, a prerelease in `tag`, or any odd tag shape is refused. The listing only names a tag. The binary still comes from `<base>/<tag>/<asset>` and must pass the same checksum and signature checks, and a tag learned this way carries no release notes, so automatic updates stay within the same minor version. A result learned while the lookup is failing is marked stale and automatic updates hold. The release workflow could attach a `latest.json` asset to each release for mirror operators to copy; it does not today.

### Ordered fallback mirrors

`updates.fallback_mirrors` is an ordered list. Each entry is a download base, optionally followed by `|` and the URL of its `latest.json` when the listing is not served next to the release folders. When the primary check or download fails, the entries are tried in order, with `updates.fallback_release_base_url` always first and `updates.fallback_mirrors_max` capping the count. Every entry must be https without credentials, and every release taken from a mirror must carry a valid signature bundle, otherwise that mirror is skipped and the next one is tried. The default list is empty.

```bash
levelrail-cli settings runtime set updates.fallback_mirrors '["https://codeberg.org/glinr/levelrail/releases/download|https://codeberg.org/glinr/levelrail/raw/branch/mirror-meta/latest.json"]'
```


## Troubleshooting

### Upgrade fails and rolls back automatically

The new release was downloaded and started, but did not become healthy within the timeout window.

Likely cause: a schema migration failed, the new release has a bug, or the timeout is too short for the system's speed.

How to confirm: check Settings > Updates > Upgrade attempts to see the exact step that failed and any error output. Also check `sudo journalctl -u levelrail -n 100` to see startup logs and any database errors.

Fix: if the error is a database issue (migration failure), a backup was taken and can be restored. If it is a code bug, wait for a fixed release and try again. If the timeout is insufficient (slow disk, large database), increase `--timeout` when running the self-upgrade and try again.

### A schema migration blocks the upgrade

The preflight check is blocking because a breaking change requires manual action before upgrading.

Likely cause: the new release contains a database schema change that needs acknowledgement or preparation.

How to confirm: open Settings > Updates and scroll to the Version card. It lists all breaking changes that need acknowledgement by clicking the checkbox next to each one. Or run `levelrail-cli upgrade --plan` to see the list.

Fix: read each breaking change description in the card (or CLI output) to understand what it means, then acknowledge it by checking the checkbox or passing `--ack-breaking <id>` to the CLI. The change tells you any pre-upgrade steps needed (e.g., backing up certain data). Once all are acknowledged, the upgrade proceeds.

### The old binary refuses to start after a failed upgrade

The control plane exited with status 78 and printed that the database is newer than the binary.

Likely cause: a migration ran in the new version but that version crashed, and now the rolled-back old binary cannot read the migrated schema.

How to confirm: check `sudo systemctl status levelrail` and `sudo journalctl -u levelrail -n 20`. The output names the version that last ran successfully and the current version.

Fix: there is no going back. Install the new release again with `curl -fsSL https://github.com/glincker/levelrail/releases/latest/download/install.sh | sudo LEVELRAIL_VERSION=<new_version> sh`, which will be the only binary that can read the current database, or restore a backup from before the failed upgrade with `levelrail restore-snapshot <timestamp>` (and keep the old binary for the old schema). See [Rolling back](/upgrade-and-uninstall#rolling-back).

### The control plane does not restart after an upgrade

The service is enabled but stopped, and refuses to start.

Likely cause: the new binary cannot read the database schema (status 78, as above), or there is a permission or configuration error.

How to confirm: run `sudo systemctl status levelrail` and check the last few lines of `sudo journalctl -u levelrail -n 50`. If you see "binary older than database", see the previous troubleshooting entry.

Fix: if there is a permission error, check that `APP_DATA_DIR` is readable and writable by the user running the service. If the service file was corrupted during upgrade, run the installer again to rebuild it: `sudo sh install.sh upgrade` (download and verify it first, see [Installing](/installing)). Then restart with `sudo systemctl restart levelrail`.

Still stuck? Check [Disaster recovery](/disaster-recovery) for how to restore from a backup, or attach `sudo journalctl -u levelrail` (last 100 lines) to an issue on [GitHub](https://github.com/glincker/levelrail/issues).

## How upgrades are tested

This part is for contributors and for anyone judging how much evidence stands behind an upgrade. You do not need it to upgrade.

### What is tested on every release

An automated matrix builds a control plane database at several older schema versions, fills it with apps, environment values, secrets, domains, deploys, users, API tokens, backup targets, audit rows, plugins and model endpoints, then upgrades it to the current schema through the same start-up path a real upgrade uses. For each starting version it checks that:

- the upgrade finishes and no table loses rows;
- secrets still decrypt with the same master key, the audit hash chain still verifies and API tokens still authenticate;
- the control plane answers `/healthz` and `/readyz` on the migrated database;
- a second start does nothing, and takes no new snapshot;
- the snapshot taken before the migration holds the old schema, and restoring it brings back the old data, which then upgrades again cleanly.

Two failure cases are covered as well. A binary older than the database refuses to start, exits with status 78 and leaves the database file byte for byte unchanged. A migration that fails partway keeps the steps already committed, leaves the snapshot intact, and sends the control plane into safe mode with a migration failure reason, where the snapshot can be restored.

The two most recent starting versions run on every pull request. The full set runs in the nightly suite. Run `scripts/upgrade-fixtures/generate.sh` to write the seeded pre-upgrade databases to a folder for inspection.

### Upgrading real releases with real data

The matrix above upgrades synthetic databases in process. The release harness goes further: it runs the actual binary of an earlier release, so the old code writes the data and the old `self-upgrade` command performs the upgrade.

```bash
scripts/upgrade-harness.sh v0.9.0 v0.8.8 v0.8.7 v0.8.6
```

With no arguments it uses the last four released tags. `UPGRADE_HARNESS_FROM` (comma list) or `UPGRADE_HARNESS_VERSIONS_FILE` (one tag per line) override that, and `UPGRADE_HARNESS_COUNT` changes the default count. On linux the script first downloads the published server binary for each tag into a cache outside the repo and verifies it against `checksums.txt`; anywhere else, or when that fails, the tag is built from source.

Each tag is built from its own source (an archive of the tag plus `go build`, in a temporary directory) or taken from `LEVELRAIL_UPGRADE_FROM_BINARY_DIR/<tag>/levelrail`. The test is `TestReleaseUpgradeHarness` in `cmd/levelrail`; it is skipped unless `LEVELRAIL_UPGRADE_FROM_TAGS` is set and under `go test -short`. `LEVELRAIL_UPGRADE_TARGET_VERSION` names the version the current build reports (default `v0.8.99`). It needs about 2 GiB of disk and several minutes per tag.

For each tag the harness:

1. starts the old release on an empty data directory and seeds it through its HTTP API: an app, an app secret, a database record, a second user and the audit rows those calls produce, plus a probe row written straight into the database;
2. runs `self-upgrade --dry-run` and checks that it changes nothing (version, schema, binary, no restore point), then upgrades to the current build with `self-upgrade` and checks that the app, secret value (decrypted with the same master key), database record, user and probe row are unchanged, that no audit row was lost and that the audit chain verifies;
3. checks the restore point: it holds the previous release's binary byte for byte and a database copy that passes `PRAGMA integrity_check` and contains the seeded app;
4. creates a change after the upgrade, then restores the point with `levelrail restore-point` and checks the old version is running again with the seeded data intact;
5. upgrades to a release that rewrites the database and never becomes healthy, and checks the automatic restore: the previous binary is back byte for byte, the database is the pre-upgrade one and every seeded record is intact;
6. upgrades again, then attempts a downgrade with `self-upgrade --to <old tag>`, which is refused without touching the binary. It then marks the database as written by a newer release and starts the old binary on it: the binary must exit with status 78, leave the database file byte for byte unchanged, and the current release must start again once the marker is removed.

#### Last run

The tags above are examples. The table is a dated record of what was actually run. The older-release matrix in [Upgrade compatibility](/upgrade-compatibility#upgrade-matrix) uses its own list of sources.

Run on a developer machine (macOS arm64, loopback ports only, each tag built from source), 2026-10-30, against the current release branch. Every row passed the seeded-data, restore point, `--dry-run`, manual restore, automatic restore and refused-downgrade checks. The seeded root token authenticated after each upgrade.

| From | Result | Date |
| --- | --- | --- |
| v0.8.8 | pass | 2026-10-30 |
| v0.8.7 | pass | 2026-10-30 |
| v0.8.6 | pass | 2026-10-30 |
| v0.8.5 | pass | 2026-10-30 |
| v0.8.4 and older | not tested | |

Not covered: published linux binaries on a linux host (the download path is untested here), systemd, agent reconnection.

#### Cross-release schema migration

`TestReleaseUpgradeSchemaMigration` and `TestReleaseUpgradeSchemaAutoRestore` (same switch, same `scripts/upgrade-harness.sh`) upgrade a data directory that the real v0.8.2 binary created to the current build. v0.8.2 ships migrations up to 2830 and the current tree ships more, so the upgrade runs real migrations on real data. It seeds a legacy single-row email backend (SMTP, with a stored password) and an app spend cap through the v0.8.2 API, sends a test email through a local SMTP sink to prove the credential works, and then checks:

1. email: `prov_primary` exists in `email_providers` with every non-secret column equal to the old `email_settings` row, `GET /api/v1/settings/email` and `GET /api/v1/settings/email/providers` agree, the primary reports its credential as set, and a test send through the primary reaches the sink with the original password. The deprecated `PUT /api/v1/settings/email` still round-trips, keeps the credential when none is sent, and both views follow it;
2. spend caps: the cap row and its history survive unchanged, `guard_mode` is `alert`, no budget or override is blocking, and the app's deploy guard reports allowed;
3. migrations: `schema_migrations` holds exactly the shipped list (no gaps, no extras, names match), the migrations the old release had are not applied again, the new ones carry an `applied_at` from the upgrade, and restarting the current build against the same data directory changes nothing and takes no snapshot;
4. downgrade: the v0.8.2 binary started on the upgraded database exits with status 78, prints the documented message, and leaves the database file (and its WAL) byte for byte unchanged. `self-upgrade --to v0.8.2` is refused too;
5. restore: the pre-upgrade restore point holds the v0.8.2 binary and a database at the old schema with no `email_providers` table. In `TestReleaseUpgradeSchemaAutoRestore` the current build migrates for real, its health check is made to fail, and the v0.8.2 `self-upgrade` rolls back on its own: the old binary, schema, migration list, legacy email row, cap and probe row all come back, v0.8.2 sends the test email again, and a later upgrade migrates the restored data cleanly.

The manual path is covered too: `levelrail restore-point` no longer opens the live database to record the attempt when that database is on an older schema than the running binary, so a restore to an older release is not migrated forward again. The attempt is recorded at the next boot. The harness runs this step by default.

`TestUpgradeSchemaMigrationInProcess` is the fast version and runs under `go test -short`: it builds the schema v0.8.2 shipped from the real migration files, seeds a legacy email row and a cap, migrates to the current tree and checks the backfill, the `alert` default, the migration list and that a reopen is a no-op. It does not use a release binary.

#### What this does and does not prove

Proven for v0.8.1 and v0.8.2 as the starting release: data written by the old binary survives the upgrade, a failed verification puts back the old binary and database, a restore point restores a working old release, and a downgrade is refused by both the upgrade command and the old binary's start-up guard.

Limits:

- The newer-database state in step 6 of the first test is simulated with a marker row. The schema migration tests above use the real schema difference instead.
- A manual restore point restore only swaps the database when the schema differs, so with equal schemas it keeps the database ("database kept") and the harness checks exactly that. The database swap on restore is proven by step 5 (automatic restore), where the failing release rewrites the database.
- No containers run: the harness uses the control plane in dev mode without Docker, so app deploys, agent reconnection and the unit file restore (systemd) are not exercised. The agent reconnect part of the verification is skipped because no agent is enrolled.
- The release is served from a local test server over plain HTTP with `LEVELRAIL_INSECURE_MIRROR`, so the signature check reports "no signature bundle, checksum only". Signature verification has its own tests.
- The harness runs on demand, on a developer machine or a CI job. It is not part of the pull request lane.

### What is checked before a release is published

`release.yml` runs a release gate before any binary, package or image is published. It fails the release when:

- the release manifest does not name the tag and the schema version the candidate binary reports;
- the candidate's schema is lower than the previous published release's, because installs of that release could never upgrade to it;
- the previous release's binary, started on seeded data, cannot be stopped and replaced by the candidate on the same data directory, healthy on `/readyz` and at the candidate's schema version;
- the candidate starts on a database newer than itself instead of exiting with status 78.

The first release after this gate existed has no earlier schema manifest to compare, so a missing previous release is a warning, and a previous release without a manifest is compared through its own `version --json`. Run `scripts/release-gate.sh --help` to rehearse it locally against two binaries, and `scripts/test-release-gate.sh` to test the gate itself.

## Next steps

<CardGroup cols={2}>
<Card title="Installing" href="/installing">

First install and the installer's own upgrade.

</Card>
<Card title="Disaster recovery" href="/disaster-recovery">

Restore from backups after a failed upgrade.

</Card>
</CardGroup>
