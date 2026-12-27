---
title: "Built-in object storage"
tag: "Beta"
description: Run an S3-compatible object gateway on your own server, create buckets in it and hand their keys to apps as environment variables.
"og:url": "https://docs.levelrail.com/builtin-object-storage"
---

Built-in object storage runs an S3-compatible gateway container on the control plane's server, so an app can get a bucket without an outside storage account. It is off until you turn it on. To use buckets you already have elsewhere, see [Object storage](/object-storage).

It needs a master key on the control plane. Apps on the control plane's server can reach built-in buckets.

## Turn it on

In the dashboard, open **Settings, Storage destinations** and use the **Built-in storage** section. With the CLI:

```bash
levelrail-cli storage builtin enable
levelrail-cli storage builtin status
```

The API is `GET` and `PUT` on `/api/v1/settings/object-storage`.

## Create a bucket and bind it to an app

A bucket created without a destination goes into built-in storage.

```bash
levelrail-cli storage buckets create --name uploads --app my-app
```

The app gets these variables at its next container start: `S3_BUCKET`, `S3_PREFIX`, `S3_ENDPOINT`, `S3_REGION`, `S3_ACCESS_KEY_ID` and `S3_SECRET_ACCESS_KEY`. Pass `--env-prefix` to use another prefix than `S3`, for example when one app has several buckets.

The command waits until the bucket is ready and exits nonzero if it fails or the wait times out. `--no-wait` returns right after the bucket is recorded. The wait uses `APP_CLI_PROVISION_POLL_INTERVAL` and `APP_CLI_PROVISION_WAIT_TIMEOUT`.

`--quota-mb` sets a size limit for uploads made through the dashboard and the API. `--expire-days` deletes older files.

## Manage files and keys

```bash
levelrail-cli storage buckets list
levelrail-cli storage buckets put <id> notes.txt ./notes.txt
levelrail-cli storage buckets ls <id>
levelrail-cli storage buckets rotate-key <id>
levelrail-cli storage buckets delete <id> --purge
```

`rotate-key` issues a new secret key and restarts the bound apps. Deleting a bucket that still holds files needs `--purge`.

In the bucket browser you can select several files and delete them together, and create a download or upload link that expires after 15 minutes to 7 days. Anyone with the link can use it until then.

## Copy a whole folder

```bash
levelrail-cli storage buckets put -r <id> site/images ./images
levelrail-cli storage buckets get -r <id> site/images --out ./copy
```

The command first shows a plan: new files, files that would be replaced, files left out, and the total size. It asks once before copying. Without a terminal, pass `--yes`. `--dry-run` shows the plan only, and `--skip-same-size` leaves files of the same size alone (contents are not compared). Use `""` as the prefix for the whole bucket.

- It copies, it does not sync: nothing is deleted on either side.
- Upload leaves out `.git`, symbolic links and special files. The plan says when the bucket is public or has webhooks, and names files that look like secrets.
- Download refuses keys that could leave the target folder, keys that differ only in case, and a key that is also a folder of other keys. It does not follow local symbolic links, and leaves out `.git`.
- A file whose size or modification time changed after the plan is not replaced. The bucket is listed once more after you confirm, so a change made while the upload runs is not seen. A change within the same timestamp and of the same size is not seen either.
- A full quota stops the upload. A file that is too large is reported and the others are still copied. Either way the command exits nonzero and names what was not copied. Running it again is safe.

## Unfinished uploads

A large file is uploaded in parts. If the app stops before the last part, the parts stay in the bucket and are charged, but no file appears and the stored size does not count them.

```bash
levelrail-cli storage buckets unfinished
levelrail-cli storage buckets unfinished remove <id> --older-than 7d --dry-run
levelrail-cli storage buckets unfinished remove <id> --older-than 7d
```

In the dashboard, open a bucket (**Open** in the built-in storage list, or **Browse** on an app) and choose Find unfinished uploads. You see the list before anything is removed.

- Age is measured from the last part received. An upload that is still running and is removed is stopped and must start again.
- Only uploads under the bucket's own prefix are listed or removed, and only the ones named in the confirmation.
- An upload that received data within the minimum age, or whose parts cannot be read, is not removed. The setting `bucket_unfinished.min_age` defaults to 7 days and cannot go below 1 day. `bucket_unfinished.list_max` limits how many are read at once.
- A provider that does not answer this call shows "not supported here".
- Some S3 compatible servers, MinIO among them, list unfinished uploads only when asked for one exact file name. On those an empty list does not prove there are none.
- Agent tokens cannot remove uploads. Listing them follows the same rule as listing files: an agent without production access is refused.
- Backup destinations have their own storage check.

## Webhooks

A bucket can send a signed HTTP call when a file is uploaded or deleted. Failed deliveries can be sent again once the receiver is fixed.

In the dashboard, choose **Browse files** on the bucket, find **Webhooks**, open **Deliveries** on the webhook and choose **Resend failed deliveries**.

```bash
levelrail-cli storage buckets webhooks list <bucket-id>
levelrail-cli storage buckets webhooks deliveries <bucket-id> <webhook-id>
levelrail-cli storage buckets webhooks resend <bucket-id> <webhook-id>
```

`resend` asks before it queues anything (`--yes` skips the question) and says how many deliveries it queued. The receiver may have handled a delivery before it was recorded as failed, so make it safe to receive one twice.

## Turn it off

```bash
levelrail-cli storage builtin disable
```

Apps lose access to built-in buckets until you turn it on again. Stored files are kept.

## Server settings

These are read when the control plane starts.

| Variable | Default | What it sets |
| --- | --- | --- |
| `APP_OBJECTS_HOST_PORT` | `5560` | Loopback port the control plane uses to reach the gateway |
| `APP_OBJECTS_MEM_LIMIT_MB` | `256` | Memory limit of the gateway container |
| `APP_OBJECTS_IMAGE` | a pinned [VersityGW](https://github.com/versity/versitygw) image | Gateway image |
