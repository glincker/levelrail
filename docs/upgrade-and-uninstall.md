---
title: "Upgrade, roll back or uninstall"
sidebarTitle: "Upgrade and uninstall"
description: "Check for a new version, preview it, upgrade with automatic rollback, watch progress, roll back by hand and uninstall Levelrail."
"og:url": "https://docs.levelrail.com/upgrade-and-uninstall"
---

Check first, then upgrade. The upgrade can roll itself back if the new version does not come up healthy.

## Which upgrade path

| You installed with | Do this |
| --- | --- |
| `install.sh` | `levelrail-cli upgrade --apply`, or **Settings > Updates** |
| Docker or Compose | The same, see the **Docker** tab below |
| Synology Container Manager | The same, or rebuild the Project, see [Synology updating](/synology#updating) |
| Your own binary | See the **Manual binary swap** tab below |

Preview without changing anything: `levelrail-cli upgrade --dry-run`.

## Upgrading

To update only the CLI on your laptop, run `levelrail-cli update` (or `self-update`). `update --check --exit-code` exits 10 when a newer release exists, and the old binary stays beside the new one as `levelrail-cli.bak` for rollback. See [Updating the CLI](/cli-reference#updating).

Pick the path that matches how you installed. The self-update (next section) is the safest, because it restores the database as well as the binary on failure.

### Check first, then upgrade

`levelrail-cli upgrade` (or Settings > Updates in the dashboard) runs read-only preflight checks. Nothing is applied unless you start or schedule an upgrade, or automatic upgrades fire in their nightly window (on by default on a host install until you save a policy, off in a container until you turn them on; turn off with `levelrail-cli upgrade auto set --mode off`, see [Upgrade safely](/upgrade-safely#automatic-upgrades)).

| Check | Detail |
| --- | --- |
| Release signature | The latest release publishes `checksums.txt` and its cosign signature |
| Docker Engine | Version is not on the known-bad list (`kit/upgrade/docker_known_bad.json`; replace with your own file via `APP_DOCKER_KNOWN_BAD_FILE`) |
| Free disk | Above `APP_UPGRADE_MIN_FREE_BYTES` (default 2 GiB) |
| Control plane backup | Exists and is newer than `APP_UPGRADE_MAX_BACKUP_AGE` (default 26h). **Back up now** in the dashboard, or `levelrail-cli upgrade backup-now`, clears this blocker in one step |

The CLI also takes a fresh [control plane backup](/control-plane-backup) unless you pass `--no-backup`, then prints the exact command to run. The API is `GET /api/v1/updates/preflight`.

### Preview the upgrade

`levelrail-cli upgrade --dry-run` changes nothing and prints the target version, breaking changes, the database schema move (for example `database schema 3034 -> 3048 (14 migrations will run)`), the fact that a database backup is taken before the swap, and the exact rollback commands. On a host where the service does not listen on `localhost:8080`, set `APP_API_URL` first (the address in `APP_HTTP_ADDR` of the unit); `emergency-token` prints the full line for you.

The one command that upgrades is `levelrail-cli upgrade --apply`.

### Upgrade with automatic rollback

Settings > Updates > **Upgrade to vX.Y.Z now** (or **Schedule upgrade**) and `levelrail-cli upgrade --apply` run the safe self-update. It:

1. Downloads the release and checks its checksum and cosign signature.
2. Snapshots the database.
3. Tries the new release's migrations on a copy of that snapshot.
4. Swaps the binary, restarts, and waits for health.

If the new release is not healthy within `--timeout` (90 seconds by default), the previous binary and, when the schema changed, the pre-upgrade database snapshot come back automatically. Every attempt, with its step timeline, is kept on the Updates page.

### Watching an upgrade

After you confirm, the Updates page switches to a live progress view: the ordered steps (check, download, verify checksum, verify signature, probe, back up, migration dry run, stop, swap, start, health check) with a spinner on the running one, elapsed time and an expandable log. The run is journaled on the server's disk, so reloading the page or the control plane restarting mid-upgrade (up to a couple of minutes of "Reconnecting") picks the same run back up. It ends with the new version and a release notes link, or with the step that failed, the error, and whether the previous release was restored.

`levelrail-cli upgrade --apply` streams the same log lines to stderr while it waits, and `levelrail-cli upgrade --attempts` shows finished runs. If the host command cannot even start (for example the release repository cannot be resolved), the run is recorded as refused with the error text instead of silently disappearing.

```bash
levelrail-cli upgrade --plan                    # breaking changes between here and the latest release
levelrail-cli upgrade --apply --ack-breaking ID # acknowledge flagged ones, then upgrade
levelrail-cli upgrade --attempts                # history with step timelines
```

The same engine runs on the host as `sudo levelrail self-upgrade --to <version>`. See [Upgrade safely](/upgrade-safely) for the runbook and what to do when something fails.

### Run the upgrade

<Tabs>
<Tab title="install.sh">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh upgrade
```

Replaces the binary with the newest release and keeps your unit file, chosen ports (the `10-install.conf` drop-in, see [Server already runs a proxy](/install-scenarios#server-already-runs-a-proxy)), `systemctl edit` overrides and data. It restarts the service and waits for it to come back healthy. If the new binary is not healthy within `LEVELRAIL_HEALTH_WAIT` seconds the previous binary is put back and started again.

<Warning>
The installer cannot undo a schema migration. For an upgrade that also restores the data, use the self-update above.
</Warning>

To pin a release instead of the latest, run the same verified script with:

```bash
sudo LEVELRAIL_VERSION=<version> sh install.sh
```

Re-running the installer without arguments also works: it repairs the installation and rewrites the unit file, still keeping the ports in the drop-in.
</Tab>
<Tab title="Docker">
Use **Settings > Updates** in the dashboard, or `levelrail-cli upgrade --apply`. The server checks the signed image list of the release, pulls the image by digest, tries the migrations on a copy and then starts a short-lived helper container. The helper stops the old container, archives the data volume and reads the archive back, and recreates the container with the environment, mounts, networks, ports and labels it was running with. If the new release does not become healthy, the data and the old container are put back.

- The Docker socket must be mounted and the data directory must be on a volume. Podman, Swarm and Kubernetes are not supported, the dashboard says why.
- Do not redeploy the compose project while an upgrade runs. If the compose file pins a version, change the tag afterwards; `latest` needs no edit.
- The newest archives stay in `upgrade-archives` in the data directory (`updates.restore_points_keep`, default 3). `APP_UPGRADE_STOP_TIMEOUT_SECONDS` (default 60) is how long the old container gets to stop.

`levelrail-cli upgrade status` shows how the server runs (Docker, system service or binary), whether it can upgrade itself with the one fix when it cannot, and when the last backup was taken.

To do it by hand, or to reach the first release that has this feature, pull the new tag and recreate the container:

```bash
docker pull ghcr.io/glincker/levelrail:latest
docker compose up -d
```

Or with `docker run`:

```bash
docker rm -f levelrail
# Re-run the docker run command from the Docker page
```

The named volume holding `/var/lib/levelrail-data` persists across recreation.
</Tab>
<Tab title="Manual binary swap">
Use this when you replace the binary yourself (a package, your own CI, `scp`). Build from a checkout with the version stamped (`scripts/build-linux.sh [amd64|arm64]`, output `dist/levelrail`), then swap it and run `upgrade-note` so upgrade history does not show an unknown initiator:

```bash
sudo systemctl stop levelrail
sudo install -m 0755 ./levelrail-linux-amd64 /usr/local/bin/levelrail
sudo levelrail upgrade-note --by "$USER" --reason "manual swap"
sudo systemctl start levelrail
```

Run `upgrade-note` after replacing the file and before starting the service. It names the version of the binary that runs it, so it must be the new binary. `--method` is `manual` (default), `package` or `ci`; `--data-dir` defaults to `APP_DATA_DIR`. See [Upgrade history](/upgrade-history).
</Tab>
</Tabs>

### Older binary refuses to start

A binary older than the database exits with status 78 and prints which release last ran on the data and the exact commands to recover. The installer's unit adds `RestartPreventExitStatus=78 79`, so systemd does not restart-loop it. Exit 79 means a skipped release must run first (the message names it); containers should use `restart: on-failure:3`. Nothing is modified: migrations only go forward.

Run the release it names (`LEVELRAIL_VERSION=vX.Y.Z ... install.sh upgrade`) or restore a backup taken by the older release.

### Rolling back

Before pending migrations run, the control plane snapshots its database as `levelrail-<timestamp>.db` under the data directory's backups folder. To go back after a bad upgrade, install the previous binary, stop the service, then:

```bash
levelrail restore-snapshot --list              # newest first
levelrail restore-snapshot --dry-run latest    # verify only, change nothing
levelrail restore-snapshot latest              # asks for confirmation (--yes to skip)
```

The live database is kept beside the restored one as `.before-restore-<timestamp>`. The master key is not part of a snapshot.

## Uninstalling

<Tabs>
<Tab title="install.sh">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -

# removes the service, unit file, binaries (server, CLI, lrail, levelrail-mcp)
# and installer drop-ins; keeps /var/lib/levelrail-data and your own drop-ins
sudo sh install.sh uninstall

# also deletes the data directory (database, master key, certificates) and all of
# /etc/systemd/system/levelrail.service.d, hand-written drop-ins included
sudo sh install.sh uninstall --purge
```

<Warning>
`--purge` deletes all app and deploy state, and the master key every stored secret is encrypted with.
</Warning>

Add `--dry-run` to `install`, `upgrade`, `uninstall` or `uninstall --purge` to see the plan first. It prints the version, paths, ports, the systemd unit that would be written, what uninstall keeps and what `--purge` would delete, then exits 0. It needs no root and changes nothing.

```bash
sh install.sh install --dry-run
sh install.sh uninstall --purge --dry-run
```
</Tab>
<Tab title="Docker">
```bash
docker rm -f levelrail levelrail-agent
docker volume rm levelrail-data
```
</Tab>
</Tabs>

`install.sh uninstall` removes only the [second-server firewall rules](/installing#second-server-ports) the installer added.

Uninstalling does not touch Docker itself or any containers, images, or volumes Levelrail created for your deployed apps, and `install.sh uninstall` also removes `levelrail-cli` from `/usr/local/bin`. Remove the apps' containers separately if needed.

## Next steps

<CardGroup cols={2}>
  <Card title="Install on a server" href="/installing">
    Requirements and install.sh.
  </Card>
  <Card title="Special setups" href="/install-scenarios">
    Existing proxy, small servers and preflight checks.
  </Card>
  <Card title="Install the CLI" href="/install-the-cli">
    levelrail-cli on your laptop or in CI.
  </Card>
</CardGroup>
