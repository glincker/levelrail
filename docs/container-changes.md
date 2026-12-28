---
title: "Container changes"
description: "See which files changed inside a running app container since it started from its image, with executables, system files and credential files flagged."
"og:url": "https://docs.levelrail.com/container-changes"
---

An app container normally writes very little outside its volumes and temporary directories. A new program in `/usr/bin` or an edited `/etc/passwd` is worth a look. This is a hint about where to look. It cannot show that a container is clean: changes made only in memory or in volumes, files restored after use, and a compromised host are all invisible to it.

This check lists what differs between each running container and the image it was created from. For recent deploy and configuration history, use `apps changes` instead. To keep files an app writes outside a volume, see [Keep files an app writes inside its container](/keep-app-data).

```
levelrail-cli apps container-changes my-app
levelrail-cli apps container-changes my-app --json
```

The API is `GET /api/v1/apps/{name}/container-changes` and needs `read:sensitive` access, the same as the volume file browser, since file names written at runtime can carry user data or session ids. Only paths and the kind of change (added, modified, deleted) are reported. File contents are never read.

## What is flagged

| Reason | Meaning |
| --- | --- |
| `executable` | A new or modified file with an executable bit, including in temporary directories |
| `setuid` | A new or modified file with the setuid or setgid bit, including in temporary directories |
| `symlink` | A new link pointing into a temporary, binary or library directory |
| `modified_file` | A file that came with the image was changed, which covers the app's own code |
| `added_code` | A new script or code file under the container's working directory. When the image sets none, under the directories of `containers.changes_code_roots` or directly in `/` |
| `system_binary` | A change under `/bin`, `/sbin`, `/usr/bin`, `/usr/sbin` or `/usr/local` equivalents |
| `system_library` | A change under `/lib`, `/usr/lib`, `/usr/local/lib` or the dynamic loader configuration. Newly added Python `__pycache__` files are not flagged |
| `credential_file` | A change to `/etc/passwd`, `/etc/shadow`, `/etc/group`, sudo, PAM or SSH configuration, or any `.ssh` directory |
| `scheduled_job` | A change to cron files |

Changes under `/tmp`, `/var/tmp`, `/dev/shm`, `/run`, `/var/log`, `/var/cache` and mounted volumes are normal. Unless flagged, they are only counted (`noise`) and their names are not returned. Mounted volumes are not checked at all.

`/etc/nginx/conf.d/default.conf` is rewritten by the official nginx image on every start, so a change to it is listed without a flag.

A flag is a reason to look, not proof of a break-in. Some images install packages or write scripts when they first start.

## Reading the result

`status` is `suspicious`, `incomplete` or `nothing_flagged`. When `unchecked` is above zero, part of the diff was not examined, whatever the status says. Do not read such a result as an all clear.

## Lock-down suggestion

The same answer carries `lockdown`: the directories that must stay writable if the app ran with a read-only root filesystem, worked out from what its running containers have written. Reading it changes nothing. You apply it yourself, see below.

| Field | Meaning |
| --- | --- |
| `tmpfs` | Scratch directories that are safe to lose on restart |
| `volumes` | Directories whose content should survive a restart |
| `blocked` | Written directories that a mount would break, because it would hide files from the image (`/`, system directories, the working directory) |

No suggestion is made until the newest running container is old enough (`available` is false and `reason` says why). A short sample misses writes, so test the app after applying any of it.

### Applying the suggestion

```
levelrail-cli apps container-changes my-app --apply
levelrail-cli apps container-changes my-app --undo <token>
```

`--apply` shows the suggestion, asks you to confirm (`--yes` skips the question), sets a read-only root filesystem with the `tmpfs` mounts and recreates the container. Volume paths are **not** mounted, so writes to them fail until you add volumes. It prints the `--undo` command that restores the earlier settings. Undo is refused if the app's settings changed since.

Nothing is applied when there is no suggestion yet, the list is truncated or a path is `blocked`. Protected apps and environments refuse it too. The API is `POST /api/v1/apps/{name}/lockdown` and needs `write:sensitive`.

## Getting a clean container

Restarting an app creates new containers from the image and discards the changed ones:

```
levelrail-cli apps restart my-app
```

Investigate first if you suspect a break-in, because the old container is removed. A restart does not clean volumes, and it does not fix the way someone got in.

## Limits

Apps on remote nodes are not supported yet. These [runtime settings](/runtime-settings) bound the work and apply without a restart:

| Setting | Default | Environment seed |
| --- | --- | --- |
| `containers.changes_max_entries` | 500 files listed per container | `APP_CONTAINER_CHANGES_MAX_ENTRIES` |
| `containers.changes_max_stat_calls` | 200 files checked for the executable bit per container | `APP_CONTAINER_CHANGES_MAX_STAT_CALLS` |
| `containers.changes_timeout_seconds` | 30 seconds per request | `APP_CONTAINER_CHANGES_TIMEOUT_SECONDS` |
| `containers.changes_max_raw_changes` | 20000 changed paths examined per container | `APP_CONTAINER_CHANGES_MAX_RAW_CHANGES` |
| `containers.changes_code_roots` | `/app`, `/code`, `/opt`, `/srv`, `/usr/src/app`, `/usr/share/nginx/html`, `/var/www` | `APP_CONTAINER_CHANGES_CODE_ROOTS` |
| `containers.lockdown_min_age_minutes` | 60 minutes before a lock-down suggestion | `APP_CONTAINER_LOCKDOWN_MIN_AGE_MINUTES` |

Flagged files are listed first. A diff over the examined limit is marked `truncated`. Concurrent requests for the same container share one run.
