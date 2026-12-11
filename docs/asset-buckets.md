---
title: "Assets"
description: Asset buckets serve files from an S3-compatible storage destination, private by default, with direct or CDN URLs and a CLI for upload, listing and cleanup.
"og:url": "https://docs.levelrail.com/asset-buckets"
---

Assets are files served from an S3-compatible bucket that you connect to a storage destination. A bucket starts private and serves files directly from the provider. Making a bucket public needs its name typed back to confirm it.

The dashboard has an Assets page at `/assets`. The same actions are in the CLI and the API.

## Connect a bucket

```sh
levelrail-cli assets buckets create media --target <storage-destination-id>
levelrail-cli assets buckets show media
levelrail-cli assets buckets probe media
```

`--target` is the id of a storage destination. `create` accepts `--prefix` to scope keys inside the provider bucket, and `--project` to set the owning project.

Public exposure needs the bucket name again:

```sh
levelrail-cli assets buckets set media --public --confirm-name media
levelrail-cli assets buckets set media --private
```

`probe` checks access, browser upload CORS and public exposure. Add `--origin <url>` to check uploads from a page origin, and `--fix-cors` to apply the upload CORS rule at the provider when it is missing.

Serving is `direct` by default. Use `--serving cdn` with `--cdn-base-url` to serve through a CDN. `--referrer-allow` takes a comma separated list of hosts allowed to embed public assets, and `--quota-bytes` sets a storage quota (0 means none).

## Upload and read files

```sh
levelrail-cli assets upload media ./logo.png --key brand/logo.png
levelrail-cli assets ls media --prefix brand/
levelrail-cli assets url media brand/logo.png --expires 15m
levelrail-cli assets rm media brand/logo.png
```

`--key` defaults to the file name and `--content-type` defaults to the type from the key's extension. Small files go through the control plane. Larger files go straight to the provider with a presigned URL. Set `LEVELRAIL_ASSETS_DIRECT_MAX_BYTES` to choose the cutoff in bytes. When it is unset, the CLI tries the direct route and switches on a 413 response. The upload prints the origin URL and, when the bucket uses a CDN, the CDN URL.

`url` prints a presigned URL when you pass `--expires`. The server caps the lifetime with `APP_ASSETS_PRESIGN_MAX_TTL`, which defaults to `1h`. The largest single upload is set by the runtime setting `assets.upload_max_bytes` (env `APP_ASSETS_UPLOAD_MAX_BYTES`, default 1 GiB).

## Usage and cost

```sh
levelrail-cli assets usage media --egress-gb 50
```

`usage` reports the stored size and an estimated monthly cost from list prices. The result is labelled as an estimate with the date of the price table. The count stops at `APP_ASSETS_USAGE_MAX_OBJECTS` and the result is marked truncated.

## Delete a bucket

```sh
levelrail-cli assets buckets delete media --yes
```

Deleting a bucket removes only the connection in Levelrail. Objects stay at the provider.

## Access

| Action | Ability |
| --- | --- |
| List buckets, read a bucket, read usage | `read` |
| List objects, get presigned URLs | `read:sensitive` |
| Upload and delete objects | `write` |
| Create, change, probe or delete a bucket | `write:sensitive` |

Bucket routes also honour IAM on the bucket and its project. All commands take `--json` and `--output`.

## Reference

- [CLI reference: Assets](/cli-reference#assets) lists every flag.
- [API reference](/api-reference) lists the `/api/v1/assets` routes.
- [Built-in object storage](/builtin-object-storage) and [Object storage](/object-storage) cover the storage destinations that buckets connect to.
