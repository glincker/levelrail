---
title: "Upgrade to 2.0"
description: "Back up, upgrade a server from 1.8 to 2.0, find the new beta Canvas switch and runtime settings, and roll back with the data backup."
"og:url": "https://docs.levelrail.com/upgrade-to-2-0"
---

This page covers moving a 1.8 server to 2.0. The general runbook is [Upgrade safely](/upgrade-safely); this page lists what is specific to 2.0.

## Before you upgrade

Check your version and take a verified control plane backup. Keep `master.key` somewhere safe, a backup never contains it.

```bash
levelrail-cli version
levelrail-cli upgrade backup-now
levelrail-cli upgrade --plan
```

`--plan` changes nothing and lists the breaking changes between your version and the target. See [Control plane backup](/control-plane-backup).

## What changes

| Area | In 2.0 |
| --- | --- |
| Canvas | A visual project editor and map. It is beta and off by default. Turn it on in Settings, Beta features (the `canvas` switch). It applies at once. Review and Apply also need `iac` on. See [Canvas](/canvas). |
| Project groups | Group projects in the API, CLI, wall and project switcher. See [Projects and organizations](/projects-and-organizations). |
| Saved views | Named Canvas views and saved positions per project. See [Canvas and dashboard views](/canvas-and-dashboard-views). |
| Agent images | Node agents pull their image by digest, and the release pins the agent image digest. See [Node security and upkeep](/node-security-and-upkeep). |
| Idle loops | Idle background loops start lazily and check for work on a timer. |

New runtime settings, change them live with `levelrail-cli settings runtime set <key> <value>`. Defaults are in [Runtime settings](/runtime-settings).

| Key | Meaning |
| --- | --- |
| `deploys.lazy_loop_wake_interval` | How often an idle loop checks for work (1s to 10m, default 15s). |
| `deploy.hook_timeout` | Time limit for pre-deploy hooks, release commands and init containers. |
| `projects.groups_max`, `projects.group_name_max_length`, `projects.group_members_max` | Project group limits. |
| `canvas.layout_max_bytes`, `canvas.layout_max_nodes`, `canvas.layout_coord_bound` | Saved Canvas layout limits. |
| `canvas.views_max_per_project`, `canvas.views_max_bytes`, `canvas.views_zoom_min_pct`, `canvas.views_zoom_max_pct` | Saved Canvas view limits. |

## Upgrade

On a systemd install, from the server:

```bash
levelrail-cli upgrade --apply
```

or `sudo levelrail self-upgrade --to <version>`. The upgrade takes a restore point, tries the migrations on a copy, and puts the old binary and data back if the new release is not healthy. To swap only the binary, download and verify `install.sh` as shown in [Upgrade and uninstall](/upgrade-and-uninstall), then:

```bash
sudo sh install.sh upgrade
```

On a Docker install, pull the new tag and recreate the container:

```bash
docker pull ghcr.io/glincker/levelrail:beta
docker compose up -d
```

Then run `levelrail-cli doctor` and open the dashboard. Browser sessions end on upgrade, sign in again.

## Roll back

2.0 adds schema migrations, and migrations only go forward. An older binary on a 2.0 database refuses to start: it exits with status 78, prints the database schema and the release that last ran on it, and changes nothing. Swapping the old binary back is not enough. Restore the data too.

If the upgrade itself failed health checks, it already rolled back by itself. For a manual rollback, list and restore the restore point taken before the upgrade, which puts back the binary, the unit file and the database:

```bash
levelrail-cli updates restore-points list
levelrail-cli updates restore-points restore <id> --yes
```

To restore only the control plane backup from `backup-now`:

```bash
sudo systemctl stop levelrail
sudo levelrail restore-db <data dir>/control-plane-backups/<backup file>
sudo systemctl start levelrail
```

Changes made after the backup are lost. See [Rolling back the control plane](/rollback#which-rollback-command-do-i-use) and [A binary older than the database](/upgrade-safely#a-binary-older-than-the-database).
