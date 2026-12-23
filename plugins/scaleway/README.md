# Scaleway plugin

Creates, reads and deletes Scaleway Instances so Levelrail can provision nodes there. It is a `cloud_provider` plugin and only talks to `api.scaleway.com`.

## Credential

Pass a JSON object with the secret key and the project id. The key is sent with each call and never stored or logged by the plugin.

```json
{"secret_key": "<secret key>", "project_id": "<project uuid>", "access_key": "<optional>"}
```

## API key permissions

Create an API key in the Scaleway console (IAM, API keys) for an application or user with a policy limited to the one project. Allow `InstancesFullAccess`, `BlockStorageFullAccess` (to tag a server's block volumes at create and delete them on destroy) and `ProjectReadOnly` and nothing else.

## Readiness

The capability matrix uses `GET` calls only: servers, security groups, server types, the price catalog, block volumes and billing consumption. A refused call shows as not permitted with the permission set to add (`InstancesFullAccess`, `BlockStorageFullAccess` or `BillingReadOnly`). Scaleway has no dry run, so write access is never claimed: creating servers reads as partly enabled when reads work. Remote setup and object storage are not checked.

## Behavior

- Regions are zones (fr-par-1, nl-ams-1, pl-waw-1 and the others). A server id is `<zone>/<uuid>`.
- Sizes come from the zone's server types with the hourly price in EUR.
- Create looks the host tag up first, creates once, tags the block (`sbs_volume`) volumes named in the create response `levelrail-created-<server uuid>`, sets cloud-init and powers on. The create is never retried. A volume that could not be tagged is kept and reported on destroy.
- Delete terminates the server, which only detaches block volumes, then deletes the ones carrying that create tag. One now attached to another server is left in place. Block volumes and reserved IPs you attached are never deleted: the destroy reports them by id with an error after the server is gone, and destroying again succeeds.
- Terminate deletes local volumes, so a local volume beyond the root one stops the destroy before anything is terminated, until you detach it. A created volume that could not be deleted fails the destroy and is named in the error. Destroy again to retry. Snapshots and security groups are kept.
- Reads wait and retry on a rate limit response. Writes do not.

## Cost

Instances bill by the hour until deleted. Set Levelrail's spend lock before provisioning.

## Live test

Creates the cheapest x86 server (hourly price under a hard 0.02 EUR ceiling), checks idempotency, deletes it and checks no volume or IP is left. It always removes anything carrying its unique tag.

`LEVELRAIL_LIVE_SCALEWAY=1 go test -tags live_scaleway ./plugins/scaleway -run TestLiveScaleway -count=1 -v`

Env vars needed: `SCW_SECRET_KEY`, `SCW_DEFAULT_PROJECT_ID` (names only, never commit values).
