---
title: "Doctor"
icon: "/assets/icons/lifebuoy.svg"
sidebarTitle: "Doctor"
description: One health check for the server, in the dashboard and the CLI, with a fix or a next step for every problem.
"og:url": "https://docs.levelrail.com/doctor"
---

Doctor runs one set of checks on the control plane. The dashboard page (Settings, Doctor), `levelrail-cli doctor` and `GET /api/v1/system/doctor` all call the same server-side engine, so they never disagree.

Each check reports `ok`, `warn`, `fail` or `unknown` with a plain message and, when useful, the raw evidence behind it (a path, the process holding a port, a count). A failing check offers one of three things:

- **Auto fix**: the control plane does it, after you confirm. See [Fix-it engine](/fix-it).
- **Guided fix**: one thing you do elsewhere, then Re-check.
- **Manual**: an explanation and a next step.

Checks run in parallel, each with its own timeout (`APP_DOCTOR_CHECK_TIMEOUT`, default 10s). A slow check reports `unknown` and never holds up the others.

## In the dashboard

Open Settings, Doctor. Results appear as each check finishes, grouped by area, problems first. Every problem row has Fix now or a Re-check button. **Fix all safe issues** lists exactly what will change and applies only fixes that are one click and safe; anything that restarts a service or opens access stays a separate step. The dashboard home shows a banner linking here only when a check fails.

## In the CLI

```bash
levelrail-cli doctor              # same checks as the dashboard
levelrail-cli doctor --fix                # dry run: print the plan of safe auto fixes, change nothing
levelrail-cli doctor --fix --apply        # apply the plan after asking, then re-run
levelrail-cli doctor --fix --apply --yes  # apply without asking
levelrail-cli doctor --output json
levelrail-cli doctor disk         # only the disk checks, with the top consumers and a cleanup suggestion
levelrail-cli doctor paths        # where the CLI, control plane binary, releases dir, data dir and systemd unit live, and whether each exists (offline)
levelrail-cli doctor --local      # Docker, disk and ports only, no control plane needed
```

`doctor paths` never contacts a control plane. It takes `--json`, `--output` and `--query` like the other commands, prints the `APP_HTTP_ADDR` value when that variable is set, and uses `LEVELRAIL_RELEASES_DIR` and `APP_DATA_DIR` for the releases and data dirs when they are set. With no control plane configured (no token, no `--api-url`), `doctor` runs the local checks only. `--fix` always needs a control plane, applies only fixes that are automatic and safe, and lists the rest as skipped with the command to apply them on purpose (`fixes apply ID`). Without `--apply` it only prints the plan. With `--apply` and without `--yes` it asks on a terminal and refuses to run otherwise. The exit code is 1 when any check fails, in table and JSON output alike.

### Cron and CI

`--fail-on warn` exits 1 when any check warns or fails, in table and JSON output alike. `--fail-on fail` exits 1 only on a failure. `--only ID[,ID]` runs the report for just the named check ids, for example `levelrail-cli doctor --only disk_space,control_plane_backup --fail-on warn --json`. JSON output carries `summary` with `ok`, `warn`, `fail` and `unknown` counts. Exit codes: 0 for a clean result under the chosen gate, 1 when the gate trips, other values for usage or connection errors. Without these flags nothing changes.

Expected output:

```text
STATUS  CHECK                     MESSAGE
OK      Docker daemon             reachable, engine 27.3.1
WARN    Disk space                820 MiB free, below the 1.0 GiB warning threshold
OK      Port 443 available        in use by this control plane's own ingress, as expected
FAIL    Agent on worker-2         agent is not connected

Fixes:
  Disk space:
    automatic fix available (disk.reclaim), apply with: fixes apply disk.reclaim (it deletes data)
  Agent on worker-2:
    evidence: status offline, last seen 3h0m0s ago, address 203.0.113.9
    on worker-2: check the agent service (systemctl status levelrail-agent), and that it can reach this control plane

One or more checks failed. See above.
```

## API

| Request | Purpose |
| --- | --- |
| `GET /api/v1/system/doctor` | Run everything, return one JSON report |
| `GET /api/v1/system/doctor/checks` | List the registered checks |
| `GET /api/v1/system/doctor/stream` | Server-sent events, one `check` event per finished check, then `fixes` and `done` |
| `POST /api/v1/system/doctor/checks/{id}/run` | Re-run one check |
| `POST /api/v1/fixes/{id}/apply` | Apply a fix (root, audit logged) |
| `GET /api/v1/doctor/host-readiness` | Host kernel settings, clock sync and OS support date (root, read only) |

## Checks

| Group | Check | What it looks at |
| --- | --- | --- |
| Container runtime | `docker` | Daemon reachable, engine version |
| | `install_state` | Whether an upgrade is available, you are up to date, or this is a development build whose database is newer than every release |
| | `update_available` | Warns when the cached latest stable release is newer than this build; reads the updates cache only, silent when none was fetched |
| | `container_runtime`, `docker_privilege`, `docker_guard`, `container_hardening` | Engine kind, privileges, API guard, hardening |
| | `network_pool` | Docker network address pool usage, with an auto fix for orphans |
| | `docker_orphans` | Unreferenced images, build cache, anonymous volumes, orphan networks (`APP_DOCTOR_ORPHAN_WARN_BYTES`) |
| | `after_restore` | Warns while the [review after a restore](/disaster-recovery#after-a-restore-containers-the-backup-does-not-know) is open, because clean up is off until then |
| | `backup_retention` | Scheduled database backups with no count or age rule while `backup.default_retention_hours` is 0, so every copy is kept forever. Warns only; setting a default affects future prunes and deletes nothing now |
| | `container_log_rotation` | Running containers whose json-file log has no size limit, read with one inspect per container up to `APP_DOCTOR_LOG_ROTATION_MAX_INSPECT` (50) |
| | `runtime_cve` | Compares runc with its published container escapes. A distribution build that may backport fixes, a remote node or an unknown version reads unknown, never ok. Data ships with the release; `APP_RUNTIME_ADVISORIES_FILE` points at a newer copy of the same JSON |
| | `docker_live_restore` | Warns when Docker `live-restore` is off on Linux, so a daemon restart would stop every container; skipped on Podman, swarm mode and non-Linux hosts |
| | `fd_headroom` | Warns when the control plane uses more than `doctor.fd_warn_pct` (default 70) percent of its open file limit, or when the Docker daemon limit looks low for the container count; shows the goroutine count and the systemd `LimitNOFILE` drop-in fix. Linux only, unknown elsewhere |
| | `scanner_image` | Warns when the vulnerability scanner image is a bare tag with no `@sha256:` digest. The built-in defaults are pinned |
| This server | `disk_space` | Free space on the data volume, with an auto cleanup fix |
| | `inodes` | Free inodes on the data volume (`APP_DOCTOR_INODE_WARN_PERCENT`) |
| | `docker_root_disk` | Free space under Docker's storage root |
| | `disk_hygiene` | Free space on the data dir and Docker root, Docker image, build cache, volume and container sizes (largest first) and a suggested cleanup command; warns below `APP_DOCTOR_DISK_WARN_FREE_PCT` percent free (default 10). Read-only, nothing is deleted |
| | `telemetry_budget` | Warns when the telemetry database is over its [total disk budget](/low-scale#one-disk-budget-for-telemetry) or fills within `telemetry.disk_budget_warn_days` days. Read-only |
| | `outside_cleanup` | Warns when a tracked app image or rollback image vanished from the server, or a cron file or systemd timer runs a docker prune that can remove them. Unknown, never ok, when the schedules cannot be read (containerized install, missing permission, not Linux). Read only, counts only; `images integrity` lists files and apps for platform admins |
| | `data_dir_writable`, `ram`, `cpu`, `disk_io_latency`, `database` | Data directory, memory, CPU, disk latency, SQLite |
| Network | `port_80`, `port_443` | Who holds the ingress ports |
| | `firewall` | Host firewall rules for ports 80 and 443 |
| | `public_ip`, `external_reachability_*`, `acme_reachability`, `clock_skew` | Outbound and inbound reachability, ACME, clock |
| | `dns_resolver` | Whether this server can look up public registry and git host names; fails when none resolve, warns when some do not. Containers use the same upstream name servers |
| | `dns_domains` | Whether each configured domain resolves (summary only; use `domains doctor DOMAIN` for the full diagnosis) |
| | `certificates` | Expired or stalled certificates that need an operator |
| | `dashboard_url_https` | Dashboard URL still on plain http with certificates available, with an auto fix |
| | `registry_reachability_*`, `cross_node_ingress`, `ingress_edge`, `ingress_trusted_bridge`, `ingress_peer`, `ingress_survives`, `exposure`, `cloudflare_tunnel_origin` | Registries, cross-node routing, edge policy, a warning when the trusted proxy list covers Docker bridge networks while the dashboard listens on all interfaces, whether the proxy hop reaches a non-loopback dashboard from a trusted address (warns on a NAT source rewrite), data plane resilience, exposed services, a host firewall that blocks the Cloudflare tunnel connector |
| Security | `approval_without_session` | Whether sign-ins with no other live session are allowed or held, and which approval paths exist (mail, token, host command) |
| | `master_key_rotation`, `stale_secrets`, `notification_channel_secrets`, `notify_reachable`, `secret_reveal_policy`, `legacy_tokens`, `git_connections`, `signature_pin` | Key and secret age, channel secrets, a warning when no channel or email provider can notify anyone, tokens, git provider connections, release signatures |
| Backups | `control_plane_backup`, `control_plane_dr` | Newest control plane snapshot and recovery readiness, with an auto snapshot fix |
| | `backup_freshness` | Scheduled database backups that are overdue |
| | `backup_drill` | The latest restore drill of every database and volume |
| Nodes and mesh | `agent_version_skew` | Warns when agents run an older version than the control plane (database only) |
| | `node_agent_*` | One per remote node: agent connected, last seen |
| | `agent_version_skew` | Agents older than the minimum this control plane supports |
| | `wireguard`, `udp_port`, `public_address` | Mesh readiness, only when a remote node exists |
| Hardware | GPU and network share checks | GPU attach and placement, NAS client tools |

### Host readiness

Linux hosts only; other platforms skip these checks. `host_readiness` reads `vm.max_map_count`, `fs.inotify.max_user_watches`, `fs.inotify.max_user_instances`, the clock sync marker and the OS release against a support date table. Search engines such as OpenSearch need `vm.max_map_count` of 262144, and file sync apps need many inotify watches. The check only shows the command to run, for example `sudo sysctl -w vm.max_map_count=262144` plus a line in `/etc/sysctl.d/`; it never changes the host. The floors are runtime settings under `doctor.host_*`. A template that sets `host_requirements` also shows a warning in the install response (`host_warnings`) when the local host does not meet them; the install still goes ahead.

Fixes never delete user data or volumes. The cleanup fix removes only unreferenced Docker data and keeps rollback targets; anything destructive is a manual step.

## Diagnostics bundle

`levelrail-cli doctor --bundle` writes a redacted zip (versions, doctor checks, runtime settings, node state, environment variable names, Docker and process facts, recent control plane log lines) to attach to a bug report. When a control plane is reachable the CLI downloads the zip the server builds from `GET /api/v1/system/diagnostics-bundle`; otherwise it collects the sections itself. Values are allowlisted: only booleans, numbers and durations show for environment variables and settings, everything else reads `[set]`, and log attributes outside a fixed list are dropped. `APP_SYSTEM_DIAGNOSTICS_LOG_LINES` sets how many log lines are kept (default 500). The same download is the Download diagnostics button on the Doctor page (Settings > System status).

When `observability.flight_recorder_enabled` is on and a slow request has been recorded, an instance admin's download also holds `flight-trace.out` (open it with `go tool trace`). It is not redacted, so check it before sharing.

The route needs a root token, is audited, and builds one bundle at a time (a second request gets 429). Secret-looking environment values, tokens, Authorization headers, passwords inside connection URLs and private keys are replaced with `[redacted]`, and master key files are never read. Skim the zip before sharing it. The size limit is the runtime setting `system.diagnostics_bundle_max_mb` (default 50).

See also [Troubleshooting](/troubleshooting) and the [Fix-it engine](/fix-it).
