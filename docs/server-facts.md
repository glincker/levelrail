---
title: "Server facts after a crash"
description: "Find failed system services, a full connection tracking table, zombie processes and the biggest folders on the server."
---

These checks read the control plane host only, not other servers. Both need a root token.

## Failed services, connections and zombies

```
levelrail-cli system host-facts
```

API: `GET /api/v1/system/host-facts`.

- **Failed services** come from `systemctl list-units --state=failed`, each with the command that shows why. They are not checked inside a container or without systemd.
- **Connection tracking** shows entries used and the kernel limit. It warns at `APP_CONNTRACK_WARN_PCT` percent (default 80).
- **Zombie processes** are grouped by the parent that has not collected them. For an app, the advice is its init option (`apps runtime set <app> --init`). Command lines are never read.

## Biggest folders

```
levelrail-cli system disk folders [--path /var]
```

API: `GET /api/v1/system/disk/folders?path=/var`.

Sizes are disk blocks used, listed for two levels below the path. Only names and sizes are read, never file contents. Links are not followed and other filesystems are skipped. One scan runs at a time. Folders the control plane user cannot open are counted as unreadable.

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_DISK_FOLDERS_TIMEOUT` | `20s` | Scan time limit. |
| `APP_DISK_FOLDERS_MAX_DEPTH` | `32` | Deepest level walked. |
| `APP_DISK_FOLDERS_ROWS` | `20` | Folders returned. |

A scan that reports `timed_out` or `depth_capped` shows lower bounds, not totals.
