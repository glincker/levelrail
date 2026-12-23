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
| Previews | Password protected by default. See [below](#previews-are-password-protected). |
| Cloud server spend | Spend budgets can refuse a new server. A `lock` budget can also refuse creates while an older server it covers has no stored price. Providers added by a plugin need an instance budget first. See [Spend budget lock](/spend-budget-lock). |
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

## Previews are password protected

In 2.0, pull request previews and branch deploys ask for a username and password unless the app's saved preview policy has it turned off.

- An app that never saved a preview policy gets protection. Previews and branch deploys from before the upgrade keep running and do not need a redeploy: Levelrail generates the app's password and puts it in front of them when 2.0 starts routing.
- A preview is never served without its password while protection is on. If the password cannot be created, for example because the control plane has no master key, the preview stays offline until that is fixed.
- A preview without its own domain asks for the same password on its automatic address.
- An app with a saved policy keeps the setting stored there, on or off.
- The username is `preview`. To see the generated password, select **Reveal** next to **Preview password** on the app's Previews page, or run `levelrail-cli apps preview-policy reveal-gate-password <app>`.
- To turn protection off for an app, run `levelrail-cli apps previews settings <app> --gate=false`, or clear **Require basic auth on previews** on the Previews page.
- Tell anyone who reviews previews, and update automated checks that open a preview URL, so they send the password.

See [Password protection](/previews#password-protection).

## Upgrade

On a systemd install, from the server:

```bash
levelrail-cli upgrade --apply
```

or `sudo levelrail self-upgrade --to <version>`. The upgrade takes a restore point, tries the migrations on a copy, and puts the old binary and data back if the new release is not healthy. To swap only the binary, download and verify `install.sh` as shown in [Upgrade and uninstall](/upgrade-and-uninstall), then:

```bash
sudo sh install.sh upgrade
```

On a Docker Compose install, replace your `docker-compose.yml` with the 2.0 file first. The old file uses bridge networking, where apps return gateway errors. Then pull the new tag and recreate the container:

```bash
docker pull ghcr.io/glincker/levelrail:latest
docker compose up -d
```

Then run `levelrail-cli doctor` and open the dashboard.

`install.sh upgrade` also makes two changes to the host:

- If ufw or firewalld is already active, it allows inbound `51820/udp` and the agent port (`9443/tcp` unless `APP_AGENT_ADDR` says otherwise, skipped when that address is loopback). These are for a second server. Set `LEVELRAIL_OPEN_NODE_PORTS=0` to leave the firewall alone.
- It creates a `levelrail-link` system user with no login shell, used only for linking servers.

## Roll back

2.0 adds schema migrations, and migrations only go forward. An older binary on a 2.0 database refuses to start: it exits with status 78, prints the database schema and the release that last ran on it, and changes nothing. Swapping the old binary back is not enough. Restore the data too.

If the upgrade itself failed health checks, it already rolled back by itself. For a manual rollback, list and restore the restore point taken before the upgrade, which puts back the binary, the unit file and the database:

```bash
levelrail-cli updates restore-points list
levelrail-cli updates restore-points restore <id> --yes
```

To go back to 1.8 with the backup from `backup-now`, restore the old binary and the data together. `--dry-run` lists the local backups:

```bash
sudo levelrail rollback --to v1.8.2 --dry-run
sudo levelrail rollback --to v1.8.2 \
  --restore-backup <name> --confirm-data-loss <name>
```

Use the version you upgraded from. If the host did not keep that release, [fetch it first](/rollback#applying-on-the-server).

Changes made after the backup are lost. See [Rolling back the control plane](/rollback#which-rollback-command-do-i-use) and [A binary older than the database](/upgrade-safely#a-binary-older-than-the-database).
