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
