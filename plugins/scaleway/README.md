# Scaleway plugin

Creates, reads and deletes Scaleway Instances so Levelrail can provision nodes there. It is a `cloud_provider` plugin and only talks to `api.scaleway.com`.

## Credential

Pass a JSON object with the secret key and the project id. The key is sent with each call and never stored or logged by the plugin.

```json
{"secret_key": "<secret key>", "project_id": "<project uuid>", "access_key": "<optional>"}
```

## API key permissions

Create an API key in the Scaleway console (IAM, API keys) for an application or user with a policy limited to the one project. Allow `InstancesFullAccess` and `ProjectReadOnly` and nothing else.

## Readiness

The capability matrix uses `GET` calls only: servers, security groups, server types, the price catalog and billing consumption. A refused call shows as not permitted with the permission set to add (`InstancesFullAccess` or `BillingReadOnly`). Scaleway has no dry run, so write access is never claimed: creating servers reads as partly enabled when reads work. Remote setup and object storage are not checked.

## Behavior

- Regions are zones (fr-par-1, nl-ams-1, pl-waw-1 and the others). A server id is `<zone>/<uuid>`.
- Sizes come from the zone's server types with the hourly price in EUR.
- Create looks the host tag up first, creates once, sets cloud-init and powers on. It is never retried.
- Delete terminates the server with its volumes and releases a reserved IP. A server that is already gone counts as deleted.
- Reads wait and retry on a rate limit response. Writes do not.

## Cost

Instances bill by the hour until deleted. Set Levelrail's spend lock before provisioning.

## Live test

Creates the cheapest x86 server (hourly price under a hard 0.02 EUR ceiling), checks idempotency, deletes it and checks no volume or IP is left. It always removes anything carrying its unique tag.

`LEVELRAIL_LIVE_SCALEWAY=1 go test -tags live_scaleway ./plugins/scaleway -run TestLiveScaleway -count=1 -v`

Env vars needed: `SCW_SECRET_KEY`, `SCW_DEFAULT_PROJECT_ID` (names only, never commit values).
