---
title: "Back up to Cloudflare R2 with one command"
sidebarTitle: "Back up to R2"
description: Create an R2 bucket from the Cloudflare hub, turn it into a Levelrail backup target with a bucket scoped key, and run a first backup.
"og:url": "https://docs.levelrail.com/tutorials/back-up-to-cloudflare-r2"
---

Instead of making an R2 bucket, an API token and a key pair by hand, the Cloudflare hub does it in one command. Levelrail makes a token limited to that single bucket, stores the keys in its secret store, and tests the connection. The keys are never printed.

## Before you start

- A running Levelrail instance and the CLI logged in to it.
- A Postgres database to back up, such as `main-db` from [Connect an app to Postgres](/tutorials/connect-an-app-to-postgres).
- A scoped Cloudflare API token with these permission groups:
  - Zone: Zone: Read
  - Account: Workers R2 Storage: Edit
  - the account permission to create API tokens, needed so Levelrail can mint the bucket scoped key. If it is missing, the error names the permission. Or bring your own keys, as shown below.
- The token saved to a file such as `./cf-token`.

<Steps>
<Step title="Connect the token">

```bash
levelrail-cli cloudflare connect --token-file ./cf-token
levelrail-cli cloudflare scopes
```

The `r2` feature should read enabled. In the dashboard this is under Hubs, then Cloudflare.

</Step>
<Step title="Create the bucket and the backup target">

```bash
levelrail-cli cloudflare r2 use-for-backups my-backups --name primary-r2 --create-bucket --dry-run
levelrail-cli cloudflare r2 use-for-backups my-backups --name primary-r2 --create-bucket
```

The dry run prints the plan: the endpoint, whether the bucket and token would be created. The second command does it and tests the connection. Without `--create-bucket`, a missing bucket answers `not_found`. Dumps are encrypted unless you add `--no-encrypt`.

</Step>
<Step title="Take a backup">

```bash
levelrail-cli backup-targets list
levelrail-cli backups trigger main-db --target <TARGET_ID>
levelrail-cli backups list main-db
```

Use the target id from the list. The backup should end as `succeeded`.

</Step>
<Step title="Schedule and verify">

```bash
levelrail-cli backups schedule set main-db --target <TARGET_ID> --cron "0 3 * * *" --retain 7
levelrail-cli backups verify main-db --backup <BACKUP_ID>
```

Restores work as in [Back up Postgres to S3](/tutorials/back-up-postgres-to-s3).

</Step>
</Steps>

## Bring your own keys

If you already made an R2 API token in the Cloudflare dashboard, save its key id and secret to files and Levelrail skips minting:

```bash
levelrail-cli cloudflare r2 use-for-backups my-backups --name primary-r2 \
  --key-id-file ./r2-key-id --secret-file ./r2-secret
```

## Verify

`levelrail-cli cloudflare r2 list` shows the bucket, and `levelrail-cli backup-targets test <TARGET_ID>` should report a successful connection. After the first backup, the object appears in the bucket in the Cloudflare dashboard.

## Undo

```bash
levelrail-cli backups schedule clear main-db
levelrail-cli backup-targets delete <TARGET_ID>
levelrail-cli cloudflare r2 delete my-backups --dry-run
```

Deleting the target does not delete backups already in the bucket. `r2 delete` needs `--otp <AUTHENTICATOR_CODE>`, refuses while objects remain (Levelrail never deletes objects, so empty the bucket in Cloudflare first), and refuses while a target still points at it. Also delete the bucket scoped token in the Cloudflare dashboard when you retire the bucket.

## Where to go next

- [Cloudflare R2 as a backup target](/hubs/cloudflare-r2): the same flow with API details.
- [Backups and storage](/backups-and-storage): retention and schedules.
