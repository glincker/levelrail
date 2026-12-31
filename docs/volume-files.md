---
title: "Volume files"
description: List, download, upload and delete single files in an app's named volume, and restore one file from a backup, without SSH.
"og:url": "https://docs.levelrail.com/volume-files"
---

Fix a config file or pull a log out of an app's named volume without logging in to the server. Every operation is confined to the volume: paths with `..`, absolute paths and symlinks that point outside the volume are refused.

## Dashboard

<img src="/assets/screenshots/app-volumes-light.png" alt="Levelrail Volumes tab with the size and growth chart for a named volume" className="block dark:hidden" />
<img src="/assets/screenshots/app-volumes.png" alt="Levelrail Volumes tab with the size and growth chart for a named volume" className="hidden dark:block" />

Open the app, then the Volumes tab. The Files card lists the volume, lets you open folders, download a file, upload a file into the current folder and delete a file (the delete button asks for a second click).

### Download a folder

**Download folder**, on a folder row or for the current directory, saves it as a `tar.gz` of the live volume. An empty `path` with `archive=tar.gz` downloads the whole volume.

- Symbolic links and special files are left out, and links are never followed.
- The download fails instead of ending short when a folder listing is cut off, or the folder is over the size or entry limit below. Use a [volume backup](/backups) for a folder that large.
- A folder that holds the managed mail certificate or key is refused.
- The app keeps running. A file that grows during the download is cut at the size it had when the folder was listed. A file that shrinks fails the download.

## CLI

```bash
levelrail-cli apps volumes ls web data conf
levelrail-cli apps volumes cp web data :conf/app.ini ./app.ini     # download
levelrail-cli apps volumes cp web data ./app.ini :conf/app.ini     # upload, replaces the file
levelrail-cli apps volumes cp web data --from-backup bkh_123 :conf/app.ini
levelrail-cli apps volumes rm web data conf/old.ini
```

The remote side starts with `:`. Use `-` for stdout or stdin. All commands accept `--json`.

### Copy a folder

```bash
levelrail-cli apps volumes cp -r web data ./theme :themes/mine     # upload
levelrail-cli apps volumes cp -r web data :themes/mine ./theme     # download
```

The contents of the source folder land in the target folder. The command first lists new, changed, same size and skipped files with the total size, then asks. Nothing is deleted on either side.

- `--yes` copies without asking, and is required when input is not a terminal. `--dry-run` shows the plan only.
- Files of the same size are copied too, because the size does not prove the content is the same. `--skip-same-size` leaves them.
- Upload skips symbolic links, special files and `.git`. Empty folders are not copied, and new files are not executable.
- Download refuses names that could leave the target folder, and never writes through a symbolic link inside it.
- The plan stops if a folder listing is cut off (see the list limit below).
- A file over the upload limit is reported and the rest are copied. A protected environment stops the copy at the first refusal.
- An incomplete copy exits non-zero and names what was copied and what was not. Running it again is safe.
- The app keeps running and sees the files arrive one by one.

## API

| Method and path | Ability |
| --- | --- |
| `GET /api/v1/apps/{name}/volumes/{volume}/files?path=&limit=` | read:sensitive |
| `GET /api/v1/apps/{name}/volumes/{volume}/files/content?path=` | read:sensitive |
| `GET /api/v1/apps/{name}/volumes/{volume}/files/content?path=&archive=tar.gz` | read:sensitive |
| `PUT /api/v1/apps/{name}/volumes/{volume}/files/content?path=` (raw body) | write |
| `DELETE /api/v1/apps/{name}/volumes/{volume}/files/content?path=` | write |
| `POST /api/v1/apps/{name}/volumes/{volume}/files/restore` with `{"backup_id","path","overwrite"}` | root |
| `GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/files?path=` | read:sensitive |
| `GET /api/v1/apps/{name}/volumes/{volume}/backups/{historyId}/files?path=&archive=tar.gz` | read:sensitive |

Downloads, uploads, deletes and restores write an audit entry that includes the file path. Delete removes one file, never a directory.

## Behavior

- An upload goes to a temp file and is renamed into place, so a failed or oversized upload never leaves a partial file. Existing mode and owner are kept so the app can still read what it owns.
- Restoring a file reads the succeeded backup archive and writes only that one entry back. Other files are untouched. It needs the same `root` ability as a full volume restore, and refuses to replace an existing file unless `overwrite` is set (`--overwrite` on the CLI). Browse a backup with `apps volumes ls <app> <volume> [path] --from-backup ID` or the **Browse files** button on a backup row.
- A folder in a backup downloads as a `tar.gz` from the **Browse files** dialog. Symbolic links, device files and the managed mail certificate and key are left out. The size limit is the `backups.folder_download_max_mb` runtime setting, and a download that goes over it or over `backups.browse_timeout` fails instead of ending short.
- The app keeps running. Editing a file the app has open is your call.
- Remote nodes need an agent that includes this operation; an older agent answers with an error.

## Limits

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_VOLUME_FILE_MAX_UPLOAD_MB` | `64` | Largest file accepted by upload and restore. Enforced on the control plane and again on the agent. |
| `APP_VOLUME_FILE_LIST_LIMIT` | `1000` | Most entries returned for one directory. The response says when the list was truncated. |
| `APP_VOLUME_FOLDER_MAX_MB` | `1024` | Most file data in one folder download. |
| `APP_VOLUME_FOLDER_MAX_ENTRIES` | `10000` | Most files and folders in one folder download. |
| `APP_VOLUME_FOLDER_DOWNLOADS` | `4` | Most folder downloads running at once on this server. Another one gets a 429 until one ends. |
