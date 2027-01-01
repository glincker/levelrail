---
title: "Fix-it engine"
icon: "/assets/icons/lifebuoy.svg"
sidebarTitle: "Fix-it engine"
description: Turn a failing readiness or doctor check into a previewable, verifiable fix.
"og:url": "https://docs.levelrail.com/fix-it"
---

A failing check used to be a sentence you had to translate into a command. The fix-it engine turns the common ones into typed fixes you can preview, apply, and re-verify from the dashboard or the CLI.

## What a fix is

Each fix belongs to one check and has a tier:

| Tier | What happens |
| --- | --- |
| `auto` | One click. The control plane makes the change, then re-runs the check. |
| `guided` | The exact command or snippet for your environment, plus a re-check button. |
| `manual` | A step only you can take, with the reason it cannot be automated here. |

Every fix also states its risk (`safe`, `restarts`, `exposes`), whether it can be undone, and a list of the concrete changes it will make before you confirm.

## Built-in fixes

| ID | Check | Tier | What it does |
| --- | --- | --- | --- |
| `mesh.public_address.set` | Control plane public address | auto | Saves the address agents dial as a setting that overrides `APP_AGENT_ADVERTISE_HOST`, no restart. Candidates come from interface addresses and the host you opened the dashboard with. |
| `mesh.wireguard.privileges` | WireGuard support | guided | Detects systemd, Docker, or a dev run, and prints only the snippet for that environment (a systemd drop-in with `AmbientCapabilities=CAP_NET_ADMIN`, docker flags, or run as root). |
| `mesh.udp_port.holder` | UDP port available | guided | Names the process or container holding the mesh UDP port and the command to stop it. The port is fixed, so there is no pick-another-port tier yet. |
| `disk.reclaim` | Disk space (the low-disk banner) | auto | Previews unused containers, dangling images, anonymous volumes, build cache, and orphaned networks with sizes, then prunes them. Rollback images are kept. It deletes data, so it always needs an explicit confirmation and cannot be given a standing approval. Volumes are deleted only when `delete_orphan_volumes` is on in the cleanup policy. When the cleanup engine is not running, only unused images and build cache are removed. |
| `docker.network_pool.prune` | App network pool | auto | Removes orphaned app networks to free subnets. |
| `alerts.defaults.create` | Default alert rules | auto | Creates the shipped alert rules for node disk space, node offline, failed deploys and expiring certificates, only for kinds no rule covers yet. Thresholds come from the same env defaults and settings as the first-boot defaults. It adds no channel and sends nothing. Undo by deleting the listed rule ids. |
| `docker.logs.limit` | Container log rotation | auto | Sets the container log size and file count where they are 0, then restarts only the apps whose containers have no limit, one at a time. See [container log limits](#container-log-limits). |

These one-click fixes need root and cannot be given a standing approval:

| ID | What it does |
| --- | --- |
| `backups.overdue.run` | Runs every late scheduled database and app volume backup, one at a time, and reports each result. A backup already running is not started again. |
| `host.timesync.enable` | Turns time sync on with `timedatectl set-ntp true` when the control plane host has it off. It installs nothing and never sets the time. It is not offered in a container, on macOS, or while chrony or ntpd is running. Without root under systemd it shows the command instead. Undo with `timedatectl set-ntp false`. |
| `host.swap.create` | Adds a swap file on the control plane host when it has none. The size is `host.swap_size_mb`, or the size of RAM when unset, at `/swapfile-levelrail`, with a line in `/etc/fstab`. It needs free disk of twice the size and leaves existing swap alone. When the control plane is in a container or not running as root under systemd, it shows the command to run on the host instead. |

## Container log limits

The preview shows the current values, every app it will restart and every container it leaves alone. You choose the limits as `SIZE_MB:FILES`. A value you already set is kept.

```bash
levelrail-cli fixes preview docker.logs.limit
levelrail-cli fixes apply docker.logs.limit --param rotation=<SIZE_MB>:<FILES>
```

- The apply is refused if the settings or the container list changed since the preview.
- Each app must pass readiness within `projects.deploy.health_timeout_seconds`. The first that does not stops the run, and the result lists the apps that were not restarted.
- Databases, helpers, earlier releases held for rollback and containers Levelrail did not create are never restarted. They keep their log until they are recreated.
- Apps with an unnamed volume (copy the data out, then attach a volume), apps with pending env, secret or config changes and apps with no container that can be inspected are skipped.
- A restart creates a new container: files inside it that are not on a volume are lost.
- One run at a time. A run finishes even if the client disconnects, and skips an app that already has a limit.
- Protected apps, apps under a disruption budget, apps being moved and apps spread over several servers are skipped with the reason.
- Only this server is checked, up to `APP_DOCTOR_LOG_ROTATION_MAX_INSPECT` running containers. Space is freed when the old container is removed.

## Loop protection

- A fix applies only after an explicit click, unless root gave it a [standing approval](#apply-without-a-click). Re-checks may run on their own.
- Each attempt is stored with a fingerprint of the failing check result.
- After a failed attempt the fix drops one tier (auto, then guided, then manual) and shows "tried at T, still blocked because X".
- It re-arms only when the failing result changes.
- A mutating fix runs at most `APP_FIXIT_MAX_PER_HOUR` times per hour (default 3).

## Apply without a click

Root can give a single fix a standing approval. It is off for every fix until then. Only one-click fixes marked `safe` that need no choice qualify. Fixes that change whom the server trusts, or need a parameter, never do.

About once a minute the control plane checks approved fixes and applies at most one that is failing, then runs the check again.

- The hourly cap below applies, and a demoted fix waits.
- A fix is refused when the list of things it would change is empty, holds more than the `fixit.auto_max_targets` setting (default 25), or would remove more than `fixit.auto_max_reclaim_gb` (default 50).
- If the check still fails afterwards, or the control plane restarted before re-checking, the fix stops. Turn it off and on again to re-arm it.
- Stopped and refused fixes appear in the attention list for root.
- Every automatic apply is in the audit log as `fixit.auto_apply`, by `system:fixit`.
- Nothing is applied during an emergency lock.

Turn it on from the switch beside the fix, or with the CLI:

```bash
levelrail-cli fixes auto list
levelrail-cli fixes auto enable docker.network_pool.prune
levelrail-cli fixes auto enable --all
levelrail-cli fixes auto disable docker.network_pool.prune
```

`enable --all` lists every safe fix that is still off, what each does and its hourly limit, then asks. Without a terminal it needs `--yes`. It exits non-zero and names the ones that could not be turned on.

## CLI

```bash
levelrail-cli fixes list [--subject mesh] [--all]
levelrail-cli fixes preview mesh.public_address.set
levelrail-cli fixes apply mesh.public_address.set --param host=203.0.113.9 --yes
```

## API

`GET /api/v1/fixes`, `POST /api/v1/fixes/{id}/preview`, and `POST /api/v1/fixes/{id}/apply` (root). Standing approvals are `GET /api/v1/fixes/standing` and `PUT /api/v1/fixes/standing` (root) with `{"fix_id": "docker.network_pool.prune", "enabled": true}`. `disk.reclaim` and `docker.orphans.prune` (risk `deletes`) are refused unless the apply body has `"confirm": true`; `attention fix --all` and `doctor --fix` never run them. Apply responds with `fixed`, `still_failing`, `cannot_fix_here`, or `skipped`.

## Limits

The saved public address updates new join commands and readiness checks immediately. The agent TLS certificate and the mesh hub endpoint pick it up at the next control plane restart.

Failed deploys have their own approval flow, see [Repair a failed deploy](/deploy-failures#repair-a-failed-deploy).

See also [Troubleshooting](/troubleshooting).

The fix `host.sysctl.raise` raises low kernel limits on the control plane host to the values the host readiness check expects, after showing the changes.

The fix `host.overcommit.enable` sets `vm.overcommit_memory` to 1 when a Redis, Valkey or KeyDB database runs on the control plane host and the setting is still 0. It removes the memory overcommit warning those engines log.
