---
title: "Running on a small server"
icon: "/assets/icons/gear-six.svg"
sidebarTitle: "Small servers"
description: What to set when Levelrail runs on a 1 GiB single CPU server, which numbers are measured, and which are still unproven.
"og:url": "https://docs.levelrail.com/low-scale"
---

This page is for a server with about 1 GiB of RAM, one vCPU and 10 to 25 GiB of disk. It lists the settings that keep the control plane small and says plainly what has and has not been measured.

## What has been measured

All figures come from [Performance](/performance), one run per row.

| Setup | Figure | What it is |
| --- | --- | --- |
| Linux container, 0 apps | 212 MB peak RSS | Docker Desktop VM on a Mac. Not a VPS figure. |
| Linux container, 20 stopped apps | 233 MB peak RSS | Same VM, apps created then stopped. |
| macOS dev build, after trim | 71 MB physical footprint | macOS only, not comparable to RSS. |
| macOS, `minimal` profile | 162 MB RSS | From `TestFootprint`, RSS is not comparable to the row above. |
| 8 GiB test server, 18 containers | 318 MB control plane, 247 MB Docker daemon | Idle with no apps was about 160 MB. |

## What has not been measured

- No run exists on a real 1 GiB server. The 200 MB target is a goal, not a result.
- There is no committed baseline with apps running on Linux.
- Docker itself and your own apps use memory on top of the control plane.

## Settings for a small server

1. Switch to the `minimal` profile, see [Server profiles](/profiles). On `minimal` the container log caps default to 10 MB by 3 files and builds run one at a time, unless you set those yourself.
2. Pick the laptop or single server mode in the dashboard. It fills in these runtime settings, only where you have not set a value:

| Setting | Value |
| --- | --- |
| `footprint.memlimit_percent` | 75 |
| `footprint.gc_percent` | 40 |
| `build.max_parallel` | 1 |
| `containers.log_max_size_mb` | 10 |
| `containers.log_max_files` | 3 |

3. Add swap so a memory spike does not kill processes. Preview with `levelrail-cli swap`, then run `sudo levelrail-cli swap --apply`.
4. Build elsewhere when you can. A Next.js build is documented to want more than 1 GiB, see [Build performance](/build-performance).

A stored setting always wins over a mode or profile default. See [Runtime settings](/runtime-settings) for every key.

## Local backups on a small disk

The control plane snapshots itself to a local folder. These runtime settings keep that bounded:

| Setting | Default | Meaning |
| --- | --- | --- |
| `cp_backup.interval` | 24h | How often a snapshot runs. 0 turns scheduled snapshots off. |
| `cp_backup.retain` | 5 | Scheduled snapshots kept, older ones are deleted. |
| `cp_backup.automatic_retain` | 15 | Safety snapshots taken before upgrades, rollbacks and migrations that are kept. |
| `cp_backup.min_free_mb` | 512 | A snapshot is skipped, with a warning, when free disk is below this plus the database size. 0 turns the guard off. |

See [Control plane backup](/control-plane-backup).

## One disk budget for telemetry

Metrics, app logs, traces, errors and request data share one database, and one total budget covers it.

- New installs enforce the budget. Installs that upgraded only warn and preview: nothing is deleted until you turn `telemetry.disk_budget_enforce` on.
- The automatic budget is 10 percent of the data disk, between 1 and 5 GiB.
- When over budget, the oldest rows go first, in this order: traces, request data, app logs, metrics, error samples. Raw metrics that are not rolled up yet are never deleted.
- Each source keeps a minimum. Deploy logs, audit rows, deploy history and backups are never trimmed.
- Trimmed logs are gone from the database. Set up [log archiving](/log-archive) first if you need them longer.
- A database created before incremental vacuum reuses freed space instead of shrinking the file.

| Setting | Default | Meaning |
| --- | --- | --- |
| `telemetry.disk_budget_mb` | -1 | -1 sizes from the disk, 0 turns the budget off, otherwise MiB. |
| `telemetry.disk_budget_enforce` | on for new installs | Allow deleting. |
| `telemetry.disk_budget_auto_percent` | 10 | Share of the disk for the automatic budget. |
| `telemetry.disk_budget_auto_min_mb` | 1024 | Smallest automatic budget. |
| `telemetry.disk_budget_auto_max_mb` | 5120 | Largest automatic budget. |
| `telemetry.disk_budget_floor_mb` | 64 | Kept per source. |
| `telemetry.disk_budget_warn_days` | 7 | The `telemetry_budget` doctor check warns when the budget fills within this many days. |

The control plane health page and the CLI show usage per source:

```
levelrail-cli settings telemetry storage
levelrail-cli settings telemetry storage --preview
levelrail-cli settings telemetry storage --reclaim
```

## Doctor check

The `low_memory_host` check warns when the host has less memory than `doctor.low_memory_mb` (1536 by default) and the profile is not `minimal`. Set it to 0 to turn it off.
