---
title: "Cloudflare R2 as a backup target"
description: "With a connected Cloudflare hub, one command turns an R2 bucket into a backup target."
---

With a connected Cloudflare hub, one command turns an R2 bucket into a backup target. The target is a normal S3 target: endpoint `https://<account-id>.r2.cloudflarestorage.com`, region `auto`, path style addressing.

## Use a bucket

```bash
levelrail-cli cloudflare r2 use-for-backups my-backups --name primary-r2 --create-bucket
levelrail-cli cloudflare r2 use-for-storage my-files --name files-r2
```

- Levelrail creates an R2 token limited to that one bucket (Workers R2 Storage Bucket Item Write) and derives the S3 key pair from it.
- The keys go straight into the secret store. They are never printed, logged, audited or returned by the API.
- `--create-bucket` makes the bucket first when it does not exist. Without it a missing bucket answers `not_found`.
- The connection is tested right after the target is saved, and the answer includes the result.
- Add `--dry-run` to see the plan (endpoint, region, whether the bucket and token would be created) without changing anything.

The Cloudflare token behind the hub needs the account permission to create API tokens, plus R2 access. If a permission is missing the error names it.

## Bring your own keys

If you already made an R2 API token in the dashboard, pass its keys from files and Levelrail skips minting:

```bash
levelrail-cli cloudflare r2 use-for-backups my-backups --name primary-r2 \
  --key-id-file ./r2-key-id --secret-file ./r2-secret
```

## API

`POST /api/v1/cloudflare/r2/buckets/{name}/backup-target` with `{"name": "primary-r2", "create_bucket": true}`. Leave `access_key_id` and `secret_access_key` out to mint a bucket scoped token, or send both to use your own. The call needs the `write:sensitive` ability.

If the target cannot be saved, a token Levelrail just minted is deleted again. Delete the target and its token from the Cloudflare dashboard when you retire a bucket.
