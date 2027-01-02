---
title: "Backup targets, registry credentials and storage"
sidebarTitle: "Storage and volumes"
description: "Connect S3, R2, local, SFTP and NAS backup targets, test them, and manage registry credentials and the built-in registry."
"og:url": "https://docs.levelrail.com/storage-and-volumes"
---

## Why a backup target is its own resource

A backup target is a separate resource, not a field on a database or volume. Any number of databases and app volumes reference it by ID. You connect a bucket once in **Settings, Backup targets**, every backup schedule references it by `target_id`, and rotating a leaked access key happens in one place.

### Credentials are write-only

- Credentials never round-trip through the API: `access_key_id` and `secret_access_key` are accepted only in create and update request bodies.
- They are written to the secrets store before the backup target record is saved, so a failed save never orphans a credential.
- `GET` and `PUT` responses never echo credential fields, and error responses never include them.

Registry credentials follow the same pattern: only `password` is accepted, it goes to the secrets store first, and it is never echoed back. When you reference a registry credential in `app.yaml` by name, the deploy authenticates without the password being stored in the file.

Every write endpoint on this page returns `501` if the control plane has no master key configured, because none of these resources can hold a working credential without one.

## Test a connection before it is needed

Both resources expose a `POST .../test` endpoint that validates the credential without doing the real operation.

<img src="/assets/screenshots/backups-light.png" alt="Levelrail Backups page on a fresh install, prompting you to add a backup target" className="block dark:hidden" />
<img src="/assets/screenshots/backups.png" alt="Levelrail Backups page on a fresh install, prompting you to add a backup target" className="hidden dark:block" />

<Tabs>
<Tab title="Backup target">

`POST /api/v1/backup-targets/{id}/test` calls `HeadBucket` against the bucket. Nothing is uploaded or deleted.

- `401` or `403`: authentication rejected. Check the access key ID and secret access key.
- `404`: bucket not found. Check the bucket name, region, and endpoint.
- Anything else: the backup target could not be reached.

CLI: `levelrail-cli backup-targets test <id>`. Dashboard: the **Test connection** button on each row of the Backup targets table.

`HeadBucket` does not prove the key can write or delete, which backups and pruning need. A storage destination's connection test (`levelrail-cli storage test <id>`) does a full write, read, and delete round trip, see [Object storage](/object-storage#what-the-connection-test-does).

</Tab>
<Tab title="Registry credential">

`POST /api/v1/registry-credentials/{id}/test` authenticates the stored username and password against the registry host the same way a real image pull does. No image is pulled.

- Unauthorized response: authentication rejected by the registry. Check the username and password.
- Anything else: the registry could not be reached.

CLI: `levelrail-cli registry-credentials test <id>`. Dashboard: the **Test connection** button on each row of the Registry credentials table.

</Tab>
</Tabs>

### Run a write and restore drill on a backup target

`POST /api/v1/backup-targets/{id}/drill` (ability `write:sensitive`) uploads a random 256 byte sample under the `.drill/` prefix, downloads it, compares the bytes and deletes it. A pass proves the key can write, read back and delete. Because it can delete, the result carries `delete_allowed: true` and a `warning` that a leaked key could erase backups; the CLI prints it as `warning: ...`. Use object lock or a policy that denies delete to harden the target.

```bash
levelrail-cli backup-targets drill bkt_9f2a1c...
# backup target "bkt_9f2a1c...": wrote and restored a 256 byte sample (upload 84 ms, download 41 ms), cleaned up: true
```

It takes the target id and the usual API flags (`--token`, `--api-url`, `--profile`, `--json`, `--output`, `--query`). The response has `ok`, `stage`, `bytes`, `upload_ms`, `download_ms`, `cleaned_up`, `checksum_ok` and `error`.

- A storage refusal answers `200` with `ok: false`; `stage` is `upload`, `download` or `compare` and `error` holds the reason. The CLI prints `drill failed at <stage>: <error>` and exits with the check-failed code.
- `404`: no such backup target. `501`: no master key is configured, or this target type cannot run the drill. `502`: the target could not be reached.

## Backup target types

### Local directory target

For a single box, or to try backups before you have a bucket, add a `local` target. Backups, retention pruning, listing and restore verification work as with S3.

```bash
levelrail-cli backup-targets create --name nightly --provider local --path nightly
```

The directory lives under `APP_BACKUP_LOCAL_ROOT` (default `backups/` under `APP_DATA_DIR`, which must be an absolute path; otherwise local targets are refused until one is set). The path must be relative and cannot leave the root, symlinks included. Directories are created with mode `0700`. Each write checks free space against `APP_MIN_BACKUP_DISK_MB` (default `256`) and refuses with an error when the disk is below it.

<Warning>
**One-line setup for a small server.** `levelrail-cli backup-targets create --name disk --provider local` needs no credentials and no `--path` (it defaults to `local` under the root). Scheduled backups to a local target keep the newest 5 when the database or volume has no count or age rule of its own (`backup.local_keep`, live, seeded by `APP_BACKUP_LOCAL_KEEP`; the newest backup is never removed). A write is skipped with a warning when free disk is below `backup.local_min_free_mb` (default 512, seeded by `APP_BACKUP_LOCAL_MIN_FREE_MB`); 0 falls back to `APP_MIN_BACKUP_DISK_MB`. Deletes stay inside the backup root and never follow a symlink out of it. Data is streamed, so memory use stays small.

A local target lives on the server it protects. It does not help if the server is lost, wiped or its disk fails. Use an off-server target (S3, R2, B2) for data you care about.
</Warning>

<Warning>
The **Local disk** preset points at an S3 server on this machine. Backups stored on the machine they protect are lost with it. It is fine to try things out and wrong for anything you care about.
</Warning>

#### The encryption key

The card shows whether new volume backups are encrypted. The public key is never printed on the page: use **Copy public key** in the disclosure. The private key must be stored off this server, or encrypted backups cannot be restored after a disaster. Until you confirm that you did (`POST /api/v1/backups/encryption-key/ack`), the card keeps a warning. The confirmation is a statement from you, not something the control plane can verify, and it is tied to the public key, so rotating the key asks again.

### SFTP target

An `sftp` target stores backups on any server that offers SFTP over SSH, such as a NAS, a storage box or another VPS. Uploads, downloads, listing, retention pruning, the test connection and the restore drill work as with the other targets.

```bash
# 1. Read the key the server offers. Nothing is sent and nothing is stored.
levelrail-cli backup-targets scan-host-key --endpoint backup.example.com:22

# 2. Compare the fingerprint with one you got from the server owner, then pin it.
levelrail-cli backup-targets create --name nas --provider sftp \
  --endpoint backup.example.com:22 --path backups/levelrail \
  --access-key-id backup-user --private-key-file ~/.ssh/levelrail_backup \
  --host-key "ssh-ed25519 SHA256:..."
```

The dashboard does the same in two steps: **Fetch host key**, then tick that you checked the fingerprint. Pinning is always an explicit action. `--trust-new-host-key` pins whatever the server shows at that moment and prints it (trust on first use, only when you ask for it). Create and update refuse a target without a pinned key.

What the SFTP target does:

- **Host key pinning is required.** The connection is refused unless the server presents the pinned key type and SHA-256 fingerprint. A changed key fails with a clear error and is never accepted automatically. Re-pinning (`--host-key` on update, or the form) needs the credentials sent again in the same request.
- **Credentials** are a password or a private key (with an optional passphrase). They are write-only, stored encrypted with the master key, and never returned by the API or written to logs. The pinned host key is public and is shown.
- **Network policy.** Private, loopback and cloud metadata addresses are refused when connecting. The `backup.sftp_allow_private_networks` runtime setting allows private and loopback addresses (for a NAS on your LAN); metadata and link-local addresses stay refused either way.
- **Remote path.** The path is the base directory. A path or object key containing `..` is refused, and every object is addressed under that base. Relative paths start in the SSH user's login directory.
- **Limits.** Connect and idle timeouts, the number of simultaneous connections, and listing depth and size are runtime settings (`backup.sftp_*`, see [Runtime settings](/runtime-settings)). Nothing is run through a shell.
- **Atomic writes.** Objects are written to a `.partial` name and renamed into place. Interrupted uploads are not retried automatically; the next backup run starts again.
- **Test connection** writes, reads back and deletes a small probe object and reports latency. Free space is shown only when the server supports the `statvfs@openssh.com` extension.

## Test a destination before saving it

The dashboard tests a destination while you set it up, and the same check runs from the command line with the flags of `backup-targets create`:

```bash
levelrail-cli backup-targets check --provider aws --region eu-central-1 \
  --bucket my-backups --access-key-id AKIA... --secret-access-key ...
```

It connects, signs in, writes a small probe object, reads it back and deletes it, then reports which step failed. Nothing is saved. The test of an S3 destination refuses private addresses unless `backup.s3_allow_private_networks` is on.

What is verified and what is not:

- Verified by automated tests against an in-process SFTP server: upload, download, list, delete, the probe, password authentication, refusal of a changed host key, refusal of a missing pin, path traversal checks, private address refusal, and that credentials are not echoed.
- Not verified in CI: private key authentication against a real OpenSSH server, servers that need keyboard-interactive or certificate authentication (not supported), very large transfers, chrooted or Windows servers, and servers that reject the `posix-rename` extension (a remove-then-rename fallback is used and has not been exercised against one).
- Symbolic links on the server are not followed when listing. A link inside the base directory that points elsewhere could still be followed by the server on read or write, so give the SSH user a directory it owns, or a chroot, and do not rely on this client to contain it.
- A target that lives on a machine you control is still a copy you must keep: test it with `backup-targets test` and a restore drill.

### NAS target (NFS or SMB share, or SFTP)

A NAS can receive backups in two ways. SFTP needs no share: use the [SFTP target](#sftp-target) and point it at the NAS. For NFS or SMB, first register the folder as a [network share](network-shares.md), then connect it as a destination:

```sh
levelrail-cli network-shares create --name nas --protocol nfs --host nas.lan --remote-path /volume1/backups
levelrail-cli backup-targets create --name nas --provider share --share nas --path levelrail --json
levelrail-cli backup-targets test <id>
```

In the dashboard, choose **NAS share** in the connect dialog. It shows the setup steps for Synology, TrueNAS, Unraid and QNAP, can test the share before saving, and writes, reads back and removes a test file after saving.

- The share is mounted by Docker into a short lived helper container for each operation and the volume is removed afterwards. The host needs `nfs-common` or `cifs-utils`.
- `--path` is a folder inside the share. Dumps and archives are stored under their usual keys, and restic repositories under `restic-volumes`.
- Prefer NFS or SFTP: restic repositories on SMB are known to be fragile. For SMB use a dedicated NAS user, because Docker keeps the password in the volume options.
- Point in time recovery (base backups and WAL shipping) is not supported on a share target.
- A share that is used by a destination cannot be deleted.
- Maintenance (prune and check) also runs for repositories that only hold manual snapshots.

### Orphaned data

Deleting a database or app does not delete its Docker volumes, so a mistaken delete never destroys data. Volumes this control plane created whose database or app no longer exists are listed under **Orphaned data** with size, age, which resource they belonged to, and the last backup of it (a volume with no backup is flagged).

- **Inspect** shows the volume, its role (data, certificates, WAL archive), its creation time and its last backup.
- **Reclaim** deletes the volume after you type its name. The server re-checks that it is still orphaned and not mounted, so a volume an app started using again is refused. A database volume (`db-*`) can be reclaimed by a caller with the `root` ability, once its database is deleted and its undo window has ended. While the database exists or can still be restored, reclaim refuses it. Automatic cleanup never removes one.

`delete_data` also works for an app or database on another server. It removes the volumes there, plus the copies that this app's or database's own moves left on earlier servers. An app delete is refused when the app's server cannot be reached. Anything that could not be removed is named in the response (`volumes_kept`), never reported as deleted.

`levelrail-cli volumes-orphaned` checks every server and also lists the copy a move left behind, with its server. Remove an app volume with `levelrail-cli volumes-orphaned-cleanup --node <node id> --names <volume>`. A database volume (`db-*`) left on the control plane server by a deleted database is removed the same way, without `--node`, once the database can no longer be restored. It is refused while the database exists (delete it with `delete_data` instead), on another server, and when the volume is not labelled as made by this control plane. A volume on another server with no move history is shown as unverified, because it may belong to someone else, and cleanup refuses it. The dashboard card shows the control plane server only.

Wiping a stopped app's volume (`POST /api/v1/apps/{name}/volumes/{volume}/wipe`) deletes only the copy on the node the app runs on. Copies left on other nodes the app ran on earlier are not removed, and the response says so.
- Nothing is ever deleted automatically.
- When orphaned data exceeds `APP_ATTENTION_ORPHAN_BYTES` (default 1 GiB), a recommendation appears on the dashboard.

To destroy the data together with the resource, tick **Also delete the data** in the database or app delete dialog, or pass `--delete-data --confirm NAME` on `levelrail-cli databases delete` and `levelrail-cli apps delete`. The API takes `?delete_data=true&confirm=NAME` and needs `write:sensitive`. It only works for resources on the control plane's own node, and the volumes are removed after the containers are gone, so a teardown that has not finished leaves them listed as orphaned data instead.

```bash
levelrail-cli backups orphans list
levelrail-cli backups orphans reclaim app-web-uploads --confirm app-web-uploads
```

Coverage, protect-all and orphaned data are instance wide. Members of non-default teams cannot reach them.

## Registry credentials

Registry credentials authenticate to external registries such as Docker Hub or ghcr.io, so deploys can pull private images.

<Steps>
<Step title="Create the credential">

```bash
levelrail-cli registry-credentials create \
  --name ghcr-private \
  --registry-host ghcr.io \
  --username you \
  --password ghp_...
```

`--expires-at RFC3339` records an expiry you already know, such as a GitHub token's.

</Step>
<Step title="Reference it from app.yaml">

```yaml
services:
  web:
    build:
      type: image
      image: ghcr.io/you/private-app:latest
      registryCredential: ghcr-private
```

</Step>
<Step title="Test it before the next deploy relies on it">

```bash
levelrail-cli registry-credentials test <id>
```

</Step>
</Steps>

`expires_at` is informational: it drives a healthy, expiring soon, or expired badge (like TLS certificates), and nothing blocks a deploy from using an expired credential. There is no automatic rotation.

## The built-in container registry

The built-in registry is Levelrail's own `registry:2` container, a local image distribution point with no external dependency. It is separate from registry credentials above.

### Enable it

```bash
levelrail-cli registry enable --host registry.internal.example
```

This calls `PUT /api/v1/settings/registry` with `enabled: true` and the host. It generates the fixed username `levelrail` and a random password, and returns the password once. If you lose it, disable and re-enable to get a new one. Later calls (changing the host, re-enabling) leave existing credentials untouched.

```text
enabled:         true
host:            registry.internal.example
username:        levelrail
has_credentials: true
status:          running

password:        <printed once, never again>

This password is shown once and never again. Store it now, e.g.:
  docker login registry.internal.example -u levelrail
```

`levelrail-cli registry disable` (`DELETE /api/v1/settings/registry`) clears the generated credentials and is idempotent.

### Browse repositories and tags

Repositories and tags come from the running registry's HTTP API v2 catalog, authenticated server-side, so the caller never needs the password. On the dashboard, the "Existing image" picker when creating an app uses this. On the CLI:

```bash
levelrail-cli registry repositories
levelrail-cli registry tags --repository NAME
levelrail-cli registry-credentials repositories <id>
levelrail-cli registry-credentials tags <id> <repository>
```
