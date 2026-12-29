---
title: "Server config snapshots"
description: "Capture the server configuration files that matter, compare them with what is on disk now, and restore one file."
"og:url": "https://docs.levelrail.com/host-config-snapshots"
---

Levelrail snapshots a fixed list of configuration files on the control plane server, so you can see what changed and put one file back.

## What is captured

`/etc/fstab`, `/etc/hosts`, `/etc/hostname`, `/etc/crontab`, `/etc/cron.d/*`, user crontabs, systemd service and timer units, `sshd_config` and its drop-ins, sysctl files, `/etc/docker/daemon.json`, apt sources and netplan files.

Credential files are not on the list. Files containing a private key are skipped, and values that look like passwords or tokens are replaced with `[redacted]`.

## Use it

In the dashboard open **Settings**, **Backup targets**. From a terminal:

```bash
levelrail-cli host-config capture
levelrail-cli host-config list
levelrail-cli host-config files <snapshot>
levelrail-cli host-config preview <snapshot> etc/hosts
levelrail-cli host-config restore <snapshot> etc/hosts --confirm etc/hosts --otp CODE
```

All of these need a root token. A restore overwrites a server file, so it asks you to repeat the path and to confirm your identity again. Levelrail captures the current state first, so you can undo it. A redacted file cannot be restored as is: the preview lists the lines you can copy by hand.

## Schedule and limits

| Setting | Default |
| --- | --- |
| `host_config.interval` | `24h` (0 turns scheduled captures off) |
| `host_config.retain` | `30` snapshots |
| `host_config.max_file_bytes` | `262144` |

A snapshot is stored only when something differs from the last one. Snapshots need a master key, and need the control plane to run directly on the host: inside a container it cannot see the server's files.
