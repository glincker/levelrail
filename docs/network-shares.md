---
title: "Network shares"
description: Register NFS and CIFS (SMB) network shares and mount them into apps.
"og:url": "https://docs.levelrail.com/network-shares"
---

A network share is a saved record of an NFS export or a CIFS (SMB) share on your network, such as a NAS. You register it once, with the host, remote path and credentials, and test that the host answers. The record is stored by the control plane, and a CIFS password is stored encrypted with the master key, never returned by the API.

Register the share once, then attach it to any app. Levelrail mounts it on the node the app runs on, using Docker's built-in `local` volume driver.

## Add a share

<Tabs>
<Tab title="Dashboard">

Open **Settings**, then **Network shares**, and add a share. Choose NFS or CIFS and fill in the fields below.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli network-shares create --name nas-media --protocol nfs --host nas.internal --remote-path /exports/media
levelrail-cli network-shares create --name office-files --protocol cifs --host files.internal --remote-path /team --username svc-backup --password 'change-me'
```

</Tab>
</Tabs>

| Field | CLI flag | Required | Notes |
| --- | --- | --- | --- |
| Name | `--name` | yes | Display name. Must be unique; a duplicate returns a conflict error. |
| Protocol | `--protocol` | yes | `nfs` or `cifs`. |
| Host | `--host` | yes | Hostname or IP of the server, for example `nas.internal`. |
| Remote path | `--remote-path` | yes | The export or share path, starting with `/`, for example `/exports/data`. |
| Mount options | `--mount-options` | no | Extra comma separated mount options. `password` and `credentials` are rejected here. |
| Username | `--username` | CIFS only | Required for a CIFS share. |
| Password | `--password` | CIFS only | Required for a CIFS share. Stored encrypted. |

Creating a share with credentials needs the control plane's master key to be configured. Without one, the API refuses with a "not implemented" error. An NFS share carries no credentials.

## Test, update and remove

```bash
levelrail-cli network-shares list
levelrail-cli network-shares get <id>
levelrail-cli network-shares test <id>
levelrail-cli network-shares update <id> --name nas-media --protocol nfs --host nas.internal --remote-path /exports/media
levelrail-cli network-shares delete <id>
```

- `test` checks that the host answers on the protocol's port (2049 for NFS, 445 for CIFS, or the `port=` mount option), then mounts the share on the control plane's node and removes it again, so a wrong path, NFS rule or password shows before an app needs it. The mount needs a token with `write:sensitive`; with less, or where no mount can be tried, only reachability is checked and the result says so. It does not prove that an app on another node can mount the share: use `apps shares check` for that.
- `update` takes the full set of required fields again. Omit `--password` to keep the existing password; pass it to rotate it. A CIFS share needs the password again when its host, protocol or a `port`, `ip`, `addr`, `sec`, `unc` or `source` mount option changes.
- `delete` removes the record, and is refused while an app has the share attached. The control plane's secrets store has no delete operation yet, so a deleted CIFS share's encrypted password stays in the store, unreferenced.

All subcommands accept the standard `--token`, `--api-url`, `--profile`, `--json`, `--output` and `--query` flags.

## Mount a share into an app

<Tabs>
<Tab title="Dashboard">

Open the app, then **Volumes**, and use the **Network shares** card.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps shares attach web --name media --share nas-media --path /data/media
levelrail-cli apps shares attach web --name photos --share nas-media --subpath photos --path /data/photos --read-only
levelrail-cli apps shares check web
levelrail-cli apps shares list web --json
levelrail-cli apps shares detach web --name photos
```

</Tab>
</Tabs>

- A change applies at the app's next deploy or restart.
- `check` mounts every attached share on the app's node now and exits non-zero if any fails.
- Each mount shows `pending`, `ready` or `error` with the reason, for example that the NAS is not reachable from that node. A deploy fails with the same message instead of starting the app without its data.
- A path under a database data directory needs `--force`. Databases and SQLite files are unreliable over NFS and SMB.
- Nodes running an older agent report that it must be upgraded.

### Defaults and limits

- NFS mounts use `nfsvers=4` unless the share sets `vers=` or `nfsvers=`. CIFS mounts use `vers=3.0` unless it sets `vers=`.
- Before mounting, the node dials the NAS and then starts a short lived probe container. Both are bounded by `LEVELRAIL_SHARE_PROBE_TIMEOUT_SECONDS` (default 60, the dial gets a quarter), set on the process that runs the node's containers.
- The node needs the NFS or CIFS client tools (`nfs-common`, `cifs-utils` on Debian and Ubuntu).
- Docker keeps a volume's mount options, so anyone with root on the node can read a CIFS password with `docker volume inspect`. Use a NAS account that only reaches that share.

### Synology

- **NFS**: enable NFS and set the maximum protocol to NFSv4.1 (Control Panel, File Services). Add an NFS rule on the shared folder for the node's address. The remote path is the mount path DSM shows, for example `/volume1/media`. To stay on NFSv3, set the share's mount options to `nfsvers=3,nolock`.
- **SMB**: create a dedicated user with access to that one folder. The remote path is the folder name, for example `/media`. Add `uid=1000,gid=1000,file_mode=0660,dir_mode=0770` to match the user your container runs as.

A registered share can also be a backup destination, see [NAS target](storage-and-volumes.md#nas-target-nfs-or-smb-share-or-sftp). For backups over NFS, the helper containers write as root: map all users to admin (Synology squash setting) or give root write access to the folder.

## API

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/network-shares` | Read |
| `POST` | `/api/v1/network-shares` | Sensitive write |
| `GET` | `/api/v1/network-shares/{id}` | Read |
| `PUT` | `/api/v1/network-shares/{id}` | Sensitive write |
| `DELETE` | `/api/v1/network-shares/{id}` | Sensitive write |
| `POST` | `/api/v1/network-shares/{id}/test` | Read |
| `GET` | `/api/v1/apps/{name}/shares` | Read |
| `PUT` | `/api/v1/apps/{name}/shares` | Sensitive write |
| `POST` | `/api/v1/apps/{name}/shares/check` | Sensitive write |

A share does not appear on the [project topology graph](/service-topology-graph).

## Next steps

<CardGroup cols={2}>
<Card title="Backups and storage" href="/backups-and-storage">

Backup targets and volume backups.

</Card>
<Card title="App spec reference" href="/app-spec-reference">

Volumes and host-directory bind mounts.

</Card>
</CardGroup>

## Find hosts on your network

An admin can scan the server's own private network for NAS and Docker hosts, from **Find NAS** on the Network shares page or with `levelrail-cli network-shares discover`. It reads mDNS names and checks ports 22, 445, 2049, 2375 and 2376. Only private IPv4 subnets attached to the server are scanned (each narrowed to a /24), one scan at a time, and nothing is stored.

A server in a container on the default bridge network cannot see your LAN, so scanning is unavailable there. Host networking restores it. An open port 2375 means anyone on that network can control that Docker daemon.

The scan limits are the `nas.discover.*` [runtime settings](runtime-settings.md).

## Find hosts on your network

An admin can scan the server's own private network for NAS and Docker hosts, from **Find NAS** on the Network shares page or with `levelrail-cli network-shares discover`. It reads mDNS names and checks ports 22, 445, 2049, 2375 and 2376. Only private IPv4 subnets attached to the server are scanned (each narrowed to a /24), one scan at a time, and nothing is stored.

A server in a container on the default bridge network cannot see your LAN, so scanning is unavailable there. Host networking restores it. An open port 2375 means anyone on that network can control that Docker daemon.

The scan limits are the `nas.discover.*` [runtime settings](runtime-settings.md).
