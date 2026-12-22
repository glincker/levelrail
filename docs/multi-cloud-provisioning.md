---
title: "Multi-cloud provisioning quickstart"
description: "Pick a cloud provider and add a provisioned node in three commands, with the credential each provider needs. Cost and gaps are on the node provisioning page."
"og:url": "https://docs.levelrail.com/multi-cloud-provisioning"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linode/default.svg" alt="Linode" title="Linode" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/vultr/default.svg" alt="Vultr" title="Vultr" width="24" height="24" /></span></div>

[Node provisioning](/node-provisioning) explains how cloud provisioning works: the join-token flow it drives, the cloud-init script, status polling and the known gaps per provider. This page is the short version: which providers are supported, what credential each needs, and the fastest path to a running node.

## Providers at a glance

| Provider | Credential | Needed before the first server |
| --- | --- | --- |
| Hetzner Cloud | Project API token | Nothing else |
| DigitalOcean | Personal access token | Nothing else |
| Linode | Personal access token | Nothing else |
| AWS EC2 | Access key and secret, an assumable role ARN, or the control plane's own AWS identity | A default VPC in the target region |
| Azure | Service principal JSON, or workload identity federation | An existing resource group |
| GCP | Service account JSON key | A project with the `default` VPC network |

GCP has no federation mode. The reason, and the three AWS credential modes, are in [node provisioning](/node-provisioning#provider-credentials).

<Warning>
**Servers are not deleted for you**

Every provider bills by the hour while the server exists. `levelrail-cli nodes delete` removes the node record, not the VM, so delete the server at the provider too. See [Node provisioning](/node-provisioning) for cost and known gaps.
</Warning>

## Add a node

<Steps>
<Step title="Store the provider credential">

Once per provider. Paste or pipe the credential when prompted, so it stays out of shell history.

```bash
levelrail-cli nodes providers set-credential --provider hetzner
```

</Step>
<Step title="Pick a region and size">

List what your account offers rather than guessing. The ids in the next step (`fsn1`, `cx22`) are Hetzner examples only.

```bash
curl -H "Authorization: Bearer $TOKEN" \
  "https://control-plane.example.com/api/v1/node-providers/hetzner/regions"
curl -H "Authorization: Bearer $TOKEN" \
  "https://control-plane.example.com/api/v1/node-providers/hetzner/sizes?region=fsn1"
```

The dashboard's **Add node** wizard lists both live.

</Step>
<Step title="Provision and wait for ready">

```bash
levelrail-cli nodes provision --provider hetzner --region fsn1 --size cx22 --name build-1
levelrail-cli nodes provisions show <id>
```

Repeat `show` until the status is `ready`. Status moves through `creating`, `booting` and `enrolling`. Add `--role build` to make it a [build node](/build-node-routing).

</Step>
</Steps>

The same shape works for DigitalOcean, AWS, Azure and GCP: store the credential with `--provider <name>`, then provision. AWS, Azure and GCP fold account detail (key and secret or role ARN, resource group, service account) into the credential itself. See [required token scopes](/node-provisioning#provider-credentials).

## Scaleway (plugin)

Scaleway Instances are provisioned by the Scaleway plugin, which you install from the plugin list instead of shipping with Levelrail. It only reaches `api.scaleway.com`.

| Setting | Value |
| --- | --- |
| Credential | Secret key and project id, entered in the provider form |
| API key permissions | `InstancesFullAccess`, `BlockStorageFullAccess` and `ProjectReadOnly`, limited to one project |
| Regions | Zones such as `fr-par-1`, `nl-ams-1` and `pl-waw-1` |
| Price currency | EUR, hourly rate from the server type list |

Create the API key in the Scaleway console under IAM, API keys, attach a policy for the one project, and paste the secret key and the project id when you store the credential. Deleting a node's server terminates it and deletes the block volumes Levelrail created with it, which are tagged `levelrail-created-<server uuid>` at create time. If one cannot be removed the destroy fails, so destroy again to retry, or remove it in the console. Volumes and reserved IPs you attached yourself are never deleted: the destroy reports them by id, and they keep billing until you remove them. A local volume you added blocks the destroy until you detach it, because Scaleway would delete it with the server. Snapshots and security groups are kept. Servers bill by the hour while they exist, so set the spend lock before you provision.

## Alibaba Cloud (plugin)

Alibaba Cloud ECS servers are provisioned by the Alibaba Cloud plugin, which you install from the plugin list. It uses Alibaba Cloud's official Go SDK for signing and transport, configured with the key from the call only (no environment keys, no `~/.aliyun` config, no instance metadata lookup) and with the SDK's own retries off. It only reaches the `ecs.<region>.aliyuncs.com` and `vpc.<region>.aliyuncs.com` hosts of the regions it offers and `sts.aliyuncs.com`. On a new account with no network it first creates a shared VPC, one vSwitch per zone and a security group (all free, tagged `levelrail-managed`, reused by later servers and never deleted with a server), and it picks the system disk type per size and zone. It has not been run against a live account yet, so try it with a throwaway RAM user first.

### Alibaba leftovers

Destroying a server deletes the instance, and Alibaba Cloud releases the system disk Levelrail created with it. A data disk or elastic IP you attached is never deleted: the destroy reports it by id after the server is gone, and it keeps billing until you remove it. Destroying again then succeeds. If your disk is set to be released with the instance (`DeleteWithInstance` on), the destroy stops before deleting anything until you detach the disk or turn that setting off. Snapshots are kept and manual snapshots keep billing, so remove unwanted ones in the console.

Listing by the tag `levelrail-leftovers` returns, per offered region, every instance carrying the `levelrail-provision` tag, every unattached tagged disk (`disk:<region>/<id>`) and every unattached tagged EIP (`eip:<region>/<id>`), because both keep billing after a server is gone. The shared VPC, vSwitches and security group are listed too (`vpc:`, `vsw:`, `sg:`) with the reason `kept, shared network is never deleted`. Deleting one of those is refused. Only the tag value set at create time counts, so a disk or EIP tagged by an earlier destroy is neither listed nor deleted. Deleting an instance, disk or EIP reads it back first and refuses an untagged or attached one, and an id that no longer exists is success. Lists are paged with `ALIBABA_PAGE_SIZE` (default 50, at most 100). Comparing one size across regions is not offered yet because the plugin contract prices one region per call.

| Setting | Value |
| --- | --- |
| Credential | RAM user access key id and secret, optional default region, optional `role_arn` for a short lived STS role |
| RAM permissions | `AliyunECSFullAccess` on a RAM user. Main account keys are refused |
| Regions | International regions such as `ap-southeast-1`, `eu-central-1` and `us-east-1` |
| Price currency | The currency of your account, hourly pay as you go rate |

Create the RAM user, attach `AliyunECSFullAccess`, create its AccessKey, and rotate by creating the second key (two active keys at most) before deleting the old one. Validation refuses a main account key and accepts a RAM user or an assumed role.

Deleting a node's server force deletes the instance and its system disk, and no public IP or extra disk is created, so nothing keeps billing. Sizes without a price are never offered. Set the spend lock before you provision.

## Tencent Cloud (plugin)

Tencent Cloud CVM servers are provisioned by the Tencent Cloud plugin, which you install from the plugin list. It only reaches the regional `cvm` hosts of the international regions it offers and the international `vpc`, `cbs`, `tat` and `billing` hosts. Destroying a server terminates the instance with its system disk and own public address. A data disk or elastic IP you attached is never deleted: the destroy reports it by id after the server is gone, and it keeps billing until you remove it. Destroying again then succeeds. If your disk is set to be released with the instance, the destroy stops before terminating anything until you detach the disk or turn that setting off. Checking this needs `QcloudCBSReadOnlyAccess` and `QcloudVPCFullAccess`. Snapshots and the security group are kept. It has not been run against a live account yet, so try it with a throwaway CAM sub-user first.

| Setting | Value |
| --- | --- |
| Credential | API secret id and secret key, optional default region |
| Permissions | `QcloudCVMFullAccess` on a CAM sub-user, plus VPC access for security groups, never the root key |
| Regions | International regions such as `ap-singapore`, `ap-hongkong` and `eu-frankfurt` |
| Price currency | USD, hourly pay as you go rate |

Deleting a node's server terminates the pay as you go instance, which is released at once with its system disk, and no public IP or extra disk is created, so nothing keeps billing. Sizes without an hourly price are never offered. Set the spend lock before you provision.

## Credential modes

A provider whose documentation lives on a different domain than its API (for example `alibabacloud.com` against `aliyuncs.com`) lists up to 4 registrable domains in `link_domains`. They only widen which hosts `links` and a mode `docs_url` may point at. They are never added to the egress allow list, and an unrelated domain is still refused.

A provider plugin can offer several ways to connect, for example a scoped user key or a role. It declares them in its manifest with `credential_modes` (at most 4), instead of `credential_fields`. A plugin with only `credential_fields` keeps working and shows as one mode with the id `default`. Declaring both is refused.

```yaml
credential_modes:
  - id: ram-user
    label: RAM user
    summary: A scoped user key, the safest everyday choice
    recommended: true
    docs_url: https://docs.example-cloud.test/ram
    fields:
      - {name: access_key, label: Access key, required: true}
      - {name: secret_key, label: Secret key, secret: true, required: true, hint: Shown once when created}
```

Each mode has an id (lowercase letters, digits and hyphens), a label of 60 characters at most, an optional summary of 160, at most one `recommended`, and its own fields. `docs_url` must be https, without credentials or a port, on the provider's own domain. A field `hint` is plain text of 120 characters at most. The field name `mode` is reserved.

`GET /api/v1/node-providers` and the provider hub list `credential_modes` (empty for built in providers, which keep their fixed forms) and, for a connected plugin, `credential_mode`. Connect with `{"provider": "...", "mode": "ram-user", "credentials": {...}}`. Without `mode` the recommended or only mode is used. Only that mode's fields are accepted, unknown fields are refused and required ones enforced. Connecting again with another mode replaces the whole credential, and a refused validation keeps the old one. The audit log records the provider and mode id, never a value.

The plugin receives the mode's fields as one JSON object plus the key `mode` with the mode id, on every call. Read `mode` to choose how to sign requests. Plugins that ignore unknown keys keep working.

From the CLI, list the modes with `levelrail-cli nodes providers modes <id>` and connect with `levelrail-cli nodes providers connect --provider <id> --mode <mode>`. Secrets are never flags: pass `--field-file fields.json` (or `-` for stdin) with a JSON object of values, or leave required fields out to be prompted without echo. When the connection is refused the command prints the mode's docs link.

## Account readiness and one click prepare

A cloud provider plugin on contract 2 can report what its account still lacks before servers can be created (for example a network or a security group). Levelrail shows each check as ok, missing or blocked, with a link to fix a blocked one by hand.

To offer a one click fix, the plugin declares it in `plugin.yaml`:

```yaml
contract_version: 2
readiness:
  prepare_account: true
```

The host calls the prepare action only when the manifest declares it and the owner asks for it. It refuses a prepare for a plugin without the declaration, for a check id the plugin did not report, and for any caller that is not the owner. Check text is length limited and any text that contains the credential is dropped.

Prepare only adds free resources, it never deletes anything and never creates billable resources such as servers or addresses. Running it twice creates nothing new. Every prepare is written to the audit log with the provider, region, check ids and created ids.

From the CLI: `levelrail-cli nodes providers readiness ID` and `levelrail-cli nodes providers prepare ID --check CHECK --yes`. The API is `GET /api/v1/node-providers/{provider}/readiness` and `POST /api/v1/node-providers/{provider}/readiness/prepare`.

## What the permissions enable

Connecting an account shows a matrix of six capabilities: `servers_create_delete`, `account_network_prepare`, `sizes_prices`, `billing_read`, `remote_setup` and `object_storage`. Each row has a state (`enabled`, `partial`, `off` or `unknown`), the permission names it needs, and the policies that unlock it. `unknown` means not checked, which is also what a plugin without a declaration reports. The same matrix comes back from `GET /api/v1/node-providers/{provider}/readiness` (`capabilities`) and from the connect test (`capability_matrix`).

A plugin maps each capability to probe checks in its manifest. Probe check ids start with `probe_`, feed the matrix only, and are not listed as account checks.

```yaml
readiness:
  capabilities:
    - { id: servers_create_delete, needs: [ecs:RunInstances], unlocked_by: [AliyunECSFullAccess], checks: [probe_run_instances] }
```

Probes never create anything. Alibaba Cloud uses `DryRun=true` for writes (a `DryRunOperation` answer means allowed), a lookup of an id that cannot exist, and plain reads. A capability is `enabled` only when every probe passed, `partial` when some passed, and `off` when all were denied. A probe that times out or cannot decide is `unknown` and never fails the answer. `object_storage` is not probed yet and shows as not checked.

Plugins also declare an optional `display_name` (40 printable characters) that the provider list and hub return as `display_name`.

## Next steps

<CardGroup cols={2}>
<Card title="Node provisioning" href="/node-provisioning">

How it works, auth modes, cost and known gaps.

</Card>
<Card title="Multi-node" href="/multi-node">

Placement, drain, certificates and the mesh once the node is online.

</Card>
</CardGroup>
