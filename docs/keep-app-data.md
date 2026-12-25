---
title: "Keep files an app writes inside its container"
description: "Find apps that store files outside a volume, where the next deploy deletes them, and move those files onto a new volume with one button or one command."
"og:url": "https://docs.levelrail.com/keep-app-data"
---

Every deploy and every restart replaces an app's container. Files the app wrote inside it, outside a volume, are deleted with it. A SQLite database in `/app/data` or the uploads of a blog are typical examples.

Levelrail finds these files, says which app keeps how much and where, and copies them onto a new volume.

## Find them

Open the app and go to **Storage**. A card names the folders, their size and the last write. The Storage page lists every app you can see that would lose files, and the apps that could not be checked. The deploy panel shows one line when the deploy you are about to start would delete files.

```
levelrail-cli apps unsaved
levelrail-cli apps unsaved my-app
levelrail-cli apps unsaved --exit-code
```

Without an app name you get every app you can see, without folder names. `--exit-code` returns 1 when an app would lose files or could not be checked in full, for use in scripts. `set_aside` counts as no loss there. `--refresh` checks again now.

A result is one of these:

| Result | Meaning |
| --- | --- |
| `found` | Files exist that the next deploy or restart deletes. |
| `none` | Nothing was found. |
| `incomplete` | Nothing was found, but not every file could be looked at. |
| `set_aside` | Nothing looks like data, but changed files that are no cache, log or temporary file were set aside. The result says how many and in which folders. |
| `not_checked` | The container could not be read. The reason is shown. Apps on other servers, on a cluster, on an engine that cannot list changes, and stopped apps are not checked. |

Files written while the app starts, caches, logs, temporary files and changed system files are counted but not listed. A SQLite database is always listed.

## Keep them

Press **Keep these files**, look at the plan, and press **Copy and restart**. Or:

```
levelrail-cli apps unsaved keep my-app
levelrail-cli apps unsaved keep my-app --yes
levelrail-cli apps unsaved keep my-app --path /app/data --volume data --yes
```

Without `--yes` only the plan is shown. It lists the volumes the app has today, each folder with its new volume, the space needed, and every folder that would be lost.

These steps follow, in this order:

1. The app is stopped. It is offline from here on, so no write is missed.
2. The files are copied from the stopped container onto a new volume and read back. Names, owners, modes and contents must match.
3. The volume is added to the app.
4. The old container is removed, so that it can never run again without the volume.
5. The app starts in a new container with the same files.

While this runs, deploys, restarts, stops and deletes of the app are refused with status 409.

If a step before the third fails, the old container starts again with its files, and then the new volume is removed. If the app cannot go on, it stays stopped and its container and volumes are left alone, and **Try again** or `levelrail-cli apps unsaved keep my-app --yes` finishes or undoes the copy. Levelrail also tries this again by itself, after a failed attempt and after a restart of the control plane. An app that was set to stopped is finished once you start it.

In rare cases neither works, for example when the old container was removed by hand during the copy or never starts again. The app then stays stopped, and the message says whether the container still exists and which volumes hold a copy. Look at them first. **Start without the files** starts the app anyway and deletes no volume:

```
levelrail-cli apps unsaved keep my-app --start-without-files
levelrail-cli apps unsaved keep my-app --start-without-files --yes
```

File capabilities, extended attributes and setuid or setgid bits are not copied.

Once the volume is part of the app, the old container and its files are deleted. From then on the volume holds the only copy, so [set up a backup schedule](/backups-and-storage) for it.

A restart also deletes the folders you do not keep. The server refuses a selection that leaves folders out unless you confirm it, with `--leave-others` on the command line.

## Apps deployed from a file

A `compose.yaml` or `app.yaml` replaces the app's volumes at its next deploy. The plan prints the lines to add. Add them before you deploy again.

## When it is refused

- The app is protected, its environment is protected, or deploys are frozen.
- The app runs more than one replica, is not running, or a rollout is in progress.
- The disk does not have room for the copy and the working file next to it.
- The folder is `/`, a system folder, the working directory, a code folder, a link, or already covered by a mount. A volume there would hide the app's code or another mount. Set the app to write to a folder of its own instead.
- A volume with that name exists. Files are never written into an existing volume.
- The app, its settings or its files changed after the plan was shown, also while the copy runs. Read the plan again.

## Access

Folder names need `read:sensitive`. The list of all apps needs `read` and names no folders. Keeping files needs `write:sensitive`. Each run is recorded in the audit log.

| Call | Purpose |
| --- | --- |
| `GET /api/v1/storage/unsaved-data` | Every app you can see |
| `GET /api/v1/apps/{name}/unsaved-data` | One app, with the state of its last copy |
| `GET /api/v1/apps/{name}/unsaved-data/plan` | What keeping the files would do |
| `POST /api/v1/apps/{name}/unsaved-data/keep` | Start the copy, with the `plan_hash` of the plan. With `give_up` and the `give_up_hash` of the app, start it without the files |

## Settings

These [runtime settings](/runtime-settings) apply without a restart:

| Setting | Default |
| --- | --- |
| `storage.unsaved_check_interval_minutes` | 360, 0 turns the background check off |
| `storage.unsaved_apps_per_pass` | 50 apps in one background check |
| `storage.unsaved_cache_minutes` | 15 minutes until a result is read again |
| `storage.unsaved_refresh_wait_seconds` | 10 seconds before a new check can be asked for again |
| `storage.unsaved_start_grace_seconds` | 60 seconds after the start in which files count as start-up output |
| `storage.unsaved_ignored_paths` | Folders that are never reported |
| `storage.unsaved_volume_scan_mb` | 256 MB read from one image volume during a check |
| `storage.unsaved_free_margin_mb` | 1024 MB that must stay free |
| `storage.unsaved_stop_seconds` | 60 seconds to stop the app |
| `storage.unsaved_ready_minutes` | 10 minutes to wait until the app is ready |
| `storage.unsaved_plan_seconds` | 20 seconds to measure the files for a plan |
