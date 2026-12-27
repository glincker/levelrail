---
title: "Node provisioning"
description: "Create a server at Hetzner, DigitalOcean, Vultr, Linode, AWS, Azure, GCP or Oracle Cloud and enroll it as a node, with credentials, status polling and known gaps."
"og:url": "https://docs.levelrail.com/node-provisioning"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/hetzner/default.svg" alt="Hetzner" title="Hetzner" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/digitalocean/default.svg" alt="DigitalOcean" title="DigitalOcean" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/linode/default.svg" alt="Linode" title="Linode" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/vultr/default.svg" alt="Vultr" title="Vultr" width="24" height="24" /></span></div>

[Multi-node](/multi-node) covers enrolling a machine you already have. This page covers the step before that: having Levelrail create the machine at a cloud provider. For the short command sequence, see the [multi-cloud provisioning quickstart](/multi-cloud-provisioning).

Provisioning drives the same join-token enrollment that multi-node uses. The control plane mints a token, hands it to the new VM's first-boot script, and the agent enrolls the way it always does.
```mermaid
sequenceDiagram
  participant Op as Operator
  participant CP as Control plane
  participant Prov as Cloud provider API
  participant VM as New VM (cloud-init)
  participant Agent as levelrail-agent

  Op->>CP: POST /api/v1/nodes/provision
  CP->>CP: mint join token (same path as POST /api/v1/nodes/join-tokens)
  CP->>Prov: create server, cloud-init script as user-data
  Prov-->>VM: boot server
  VM->>VM: cloud-init installs Docker (get.docker.com) if missing
  VM->>Agent: start agent container with join token + CA fingerprint
  Agent->>CP: exchange token for client cert, dial control plane
  CP-->>CP: node enrolled, matched to the provision by name
  Op->>CP: GET /api/v1/node-provisions/{id}
  CP-->>Op: creating -> booting -> enrolling -> ready (or failed)
```

## Provider credentials

Store a credential once under **Settings > Cloud node providers** (`/settings/node-providers`) or with `levelrail-cli nodes providers set-credential --provider <name>`. Each provider card reads "Not connected" until you save one, and a saved credential is never shown again. It is envelope-encrypted at rest like every other integration credential.

<img src="/assets/screenshots/node-providers-light.png" alt="Levelrail Cloud node providers settings with Hetzner, DigitalOcean, AWS, and Azure cards, all not connected" className="block dark:hidden" />
<img src="/assets/screenshots/node-providers.png" alt="Levelrail Cloud node providers settings with Hetzner, DigitalOcean, AWS, and Azure cards, all not connected" className="hidden dark:block" />

`--provider-token` is accepted for scripting, but its value lands in shell history and the process list. Pipe the credential instead, or omit the flag for a no-echo prompt:

```bash
echo "$TOKEN" | levelrail-cli nodes providers set-credential --provider hetzner
```

<Tabs>
<Tab title="Hetzner">

A project API token with **Read & Write** access. Tokens are scoped to one project, and servers are created in that project.

</Tab>
<Tab title="DigitalOcean">

A personal access token with **read and write** scope.

</Tab>
<Tab title="Vultr">

Create the key in the Vultr customer portal under **Account, API**, then **Enable API**. Vultr keys have no scopes: a key can do everything the account can, so create it on a dedicated sub-user if you want to limit it. Add the control plane's public address to the key's **Access Control** list, or every call returns 401.

Levelrail needs to read regions, plans, operating systems, instances and the account, and to create and delete instances. Instances are tagged `levelrail` and `levelrail-provision-<id>`, and are created from the newest Ubuntu LTS image.

Destroy deletes by the stored instance id only, never by tag or label, and a 404 from Vultr counts as already gone, so a retried destroy is safe. Plan prices come from the plan's monthly cost in USD and feed the price cap.

</Tab>
<Tab title="Linode">

Create a personal access token in Cloud Manager under **Profile, API Tokens**. Grant **Linodes: Read/Write** and **Account: Read Only**, leave the other scopes at none, and set an expiry.

Levelrail reads regions, plans and instances, and creates and deletes instances. Instances are tagged `levelrail` and `lr-prov-<id>`. Only regions with the Metadata capability are offered, because the enrollment script runs through cloud-init, and a create in any other region is refused before a server exists.

Destroy deletes by the stored instance id only, never by tag or label, and a 404 from Linode counts as already gone, so a retried destroy is safe. Plan prices come from the plan's monthly price, and from the regional price where Linode lists one for the region you picked.

</Tab>
<Tab title="AWS">

EC2 has no single bearer token, so `set-credential --provider aws` takes one of two shapes:

- Access key and secret: `--provider-token` is the access key id and `--secret-access-key` the secret. Optional: `--session-token` for temporary credentials, `--region` for the default region (default `us-east-1`), and `--role-arn` to assume an IAM role through STS before every call. With a role set, the stored key needs only `sts:AssumeRole` on that role.
- The control plane's own AWS identity: `--use-ambient-credentials` resolves credentials from the environment, shared config or an EC2 instance profile. It only makes sense when the control plane itself runs on AWS. Combine it with `--role-arn` to narrow permissions through STS.

Full [OIDC federation](/pipelines-oidc) (`AssumeRoleWithWebIdentity`) is not supported, because it would require the control plane to be its own OIDC token issuer.

The target region needs a **default VPC**, which every account created since December 2013 has unless it was deleted. There is no option yet to name a specific VPC or subnet.

<AccordionGroup>
<Accordion title="Minimal IAM policy for the static-key path">

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Action": [
      "ec2:RunInstances",
      "ec2:TerminateInstances",
      "ec2:CreateSecurityGroup",
      "ec2:AuthorizeSecurityGroupIngress",
      "ec2:RevokeSecurityGroupIngress",
      "ec2:DeleteSecurityGroup",
      "ec2:CreateTags",
      "ec2:Describe*"
    ],
    "Resource": "*"
  }]
}
```

`ec2:Describe*` covers the region, instance type, image, VPC, subnet and security group lookups. The policy is not resource-scoped further because IAM cannot express a single ARN for an instance that does not exist yet.

</Accordion>
<Accordion title="Security groups and SSH">

Every AWS-provisioned instance shares one security group per control plane. It is created on first use and has no inbound rules, matching the "no inbound ports on managed servers" design. Reuse revokes any ingress rule found on the group, so it stays at zero inbound.

`--allow-ssh-inbound` (or the wizard's SSH toggle) puts one instance in its own dedicated group with TCP 22 open to any source. There is no per-operator key or source-IP input yet. The dedicated group is tagged so it can be removed with its instance, but that cleanup runs only when a failed provision is rolled back. `nodes delete` does not remove the VM, so a dedicated group from a normally deleted node stays until you remove it.

</Accordion>
<Accordion title="Instance sizes">

The size list is a short curated set of `t3.*` types (`t3.micro` through `t3.xlarge`), not the full EC2 catalog.

</Accordion>
</AccordionGroup>

</Tab>
<Tab title="Azure">

A service principal (Azure AD app registration) with **Contributor** on one resource group, entered as a single-line JSON object:

```json
{"tenant_id":"...","client_id":"...","client_secret":"...","subscription_id":"...","resource_group":"..."}
```

The resource group must already exist. Provisioning creates a VNet, subnet, public IP, NIC and VM inside it, never the group itself.

Region and size lookups call subscription-scoped Azure APIs that a resource-group role does not authorize. Also grant the service principal **Reader** at the **subscription** scope, or a custom role with `Microsoft.Resources/subscriptions/locations/read` and `Microsoft.Compute/locations/vmSizes/read`. Without it the wizard's pickers fail even though VM creation works.

<AccordionGroup>
<Accordion title="Workload identity federation (OIDC)" id="azure-workload-identity-federation">

Instead of `client_secret`, set `federated_token_file` to the path of a file holding a JWT signed by an external OIDC issuer your app registration trusts. It is exchanged for an Azure AD token with the OAuth2 jwt-bearer client-assertion grant, the mechanism Kubernetes and GitHub Actions use to avoid a long-lived secret. `client_secret` wins if both are set.

```json
{"tenant_id":"...","client_id":"...","federated_token_file":"/var/run/secrets/azure/tokens/token","subscription_id":"...","resource_group":"..."}
```

Levelrail does not mint the JWT. The file is re-read whenever a fresh access token is needed, so a rotated file is picked up without a restart. Trusting the issuer on the app registration is done in Azure, following Microsoft's workload identity federation docs.

</Accordion>
</AccordionGroup>

</Tab>
<Tab title="GCP">

A service account JSON key with the **Compute Instance Admin** role on the project, pasted as-is (minified to one line). The project ID comes from the key's own `project_id` field, so there is no separate project setting. A VPC network named `default` must exist in the project, which every new project has unless it was deleted.

GCP has no workload identity federation mode. Google's `external_account` credential format has no `project_id` field, so the project cannot be read reliably from it. Supporting it would mean adding a GCP-specific field next to Google's file format, which would end the "paste the key as-is" behavior.

</Tab>
<Tab title="Oracle Cloud">

Oracle uses an API signing key, not a bearer token. Create a dedicated user in its own group, give the group only the policy below, and add an API key to that user. Oracle shows the key fingerprint once you upload the public key.

```text
Allow group levelrail-provisioners to manage instance-family in compartment <name>
Allow group levelrail-provisioners to manage virtual-network-family in compartment <name>
Allow group levelrail-provisioners to read app-catalog-listing in tenancy
```

Connect it with the private key from a file or stdin. The key is never a flag value and is never echoed back:

```bash
levelrail-cli nodes providers connect --provider oracle \
  --tenancy-ocid ocid1.tenancy... --user-ocid ocid1.user... \
  --fingerprint aa:bb:... --key-file ./levelrail-oci.pem \
  --region eu-frankfurt-1 --compartment-ocid ocid1.compartment... \
  --subnet-ocid ocid1.subnet...
```

`--subnet-ocid` is optional. List what you can create, then create with a size id (Flex shapes carry their OCPU and memory in the id):

```bash
levelrail-cli nodes providers sizes --provider oracle --region eu-frankfurt-1
levelrail-cli nodes provision --provider oracle --region eu-frankfurt-1 \
  --size VM.Standard.A1.Flex:1:6 --name oci-1
```

Oracle provisioning is off until you turn on the `provision.oracle.enabled` setting, and it stays off by default. The Ampere A1 allowance settings `provision.oracle.max_a1_ocpu` and `provision.oracle.max_a1_memory_gb` default to 0, which refuses every A1 create until you raise them to what your tenancy allows. `provision.oracle.max_e2_micro` works the same way for micro instances, and other shapes need `provision.oracle.allow_paid_shapes`. Levelrail never claims a shape is free: Oracle's API does not mark one, so check your tenancy limits and pair this with a compartment quota. See [Install on Oracle Cloud](/install-on-oracle-cloud) for the quota and budget steps.

To remove a server, run `levelrail-cli nodes provisions destroy <provision-id> --yes`. To remove access, run `levelrail-cli nodes providers disconnect --provider oracle` and delete the API key from the Oracle user.

</Tab>
</Tabs>

## Connection methods

Each provider offers only the methods the control plane can use today. Pick one in the connect dialog, or deep link to it: `/settings/node-providers?connect=aws&method=role`. Closing the dialog removes both parameters from the URL.

| Method | Providers | What it stores | Least privilege |
| --- | --- | --- | --- |
| `api_token` | Hetzner, DigitalOcean, Vultr, Linode | One bearer token | Hetzner: Read & Write on a dedicated project. DigitalOcean: droplet and ssh_key create, read, delete. Vultr: an API key with the control plane address in its access control list (keys have no scopes). Linode: a personal access token with Linodes Read/Write and Account Read Only |
| `access_key` | AWS | Access key id and secret | `ec2:DescribeRegions`, `DescribeInstanceTypes`, `DescribeInstances`, `DescribeImages`, `RunInstances`, `TerminateInstances`, `CreateTags` and the security group and VPC actions |
| `assume_role` | AWS | Role ARN, plus a base key or the control plane identity | Base identity: `sts:AssumeRole` on the role only. The role carries the EC2 actions above |
| `ambient` | AWS | Nothing | The control plane's own identity (instance profile) needs the EC2 actions |
| `api_key` | Oracle Cloud | Tenancy and user OCIDs, fingerprint, private key, region, compartment | The policy above on one compartment only |
| `service_account_json` | Azure, GCP | Service principal or service account JSON | Azure: Reader on the subscription, Virtual Machine Contributor and Network Contributor on the resource group. GCP: `compute.regions.list`, `compute.machineTypes.list`, `compute.instances.create`, `get`, `delete` |
| `workload_identity_federation` | Azure | JSON with `federated_token_file`, no client secret | Same Azure roles as above |
| `manual` | Custom data center | Name, location and notes only | None, no cloud API is called |

GCP external account JSON and Azure managed identity are not wired into the provisioners yet, so they are not offered. Other providers can be added with one `provision.Provisioner` implementation (regions, sizes, create, get, delete) plus an entry in `nodeProviderNames`.

## Test connection and disconnect

**Test connection** makes one read-only call (list regions). With a credential typed into the dialog it tests that candidate and stores nothing. **Test and connect** runs the same test first and refuses to store the credential when it fails, with the missing permissions in plain language. **Test stored connection** re-tests what is saved and records the time. The credential value is never returned by any endpoint or written to the audit log.

```bash
levelrail-cli nodes providers list
levelrail-cli nodes providers connect --provider aws --method assume_role --role-arn arn:aws:iam::123456789012:role/example --use-ambient-credentials
levelrail-cli nodes providers test --provider aws
levelrail-cli nodes providers disconnect --provider aws
```

`connect` tests before storing unless `--verify=false`. Every command takes `--json`.

Access is split in two: seeing status, regions and sizes needs `read`; connecting, testing and disconnecting need `write:sensitive`; creating servers and join tokens stays `root`. Grant the middle tier to a team to let it manage provider connections without making it an admin. Connect, test and disconnect appear in the audit log with the actor. There is no automatic rotation reminder yet: the card shows who connected and when it was last tested, so rotate on your own schedule and re-test.

## Custom data center

Choose **Custom data center** for bare metal, on-prem or any VM with no cloud API. Connecting records a name, a location label and notes. **Add a node** then mints the same one-time join token and install command as the [manual enrollment flow](/multi-node). The agent dials out, so the firewall only needs outbound TCP to the control plane's agent port (9443 by default) and outbound HTTPS for image pulls.

```bash
levelrail-cli nodes providers connect --provider custom --label "Rack 4" --location Frankfurt
```

## How it works

1. `POST /api/v1/nodes/provision` (or `nodes provision`, or the Nodes page's **Add node** wizard) mints a join token through the same code path as `POST /api/v1/nodes/join-tokens`, then asks the provider to create a server with a cloud-init script as user-data.
2. The script installs Docker if the image lacks it (the same `get.docker.com` script `install.sh` uses) and starts the agent as a systemd-managed container. The join token and CA fingerprint go through a root-only environment file, not the container's command line.
3. `GET /api/v1/node-provisions/{id}` (or `nodes provisions show <id>`, or the wizard's progress view) recomputes status on every call. It asks the provider whether the server is up and checks whether a node with the expected name has enrolled. Status moves through `creating`, `booting`, `enrolling` and `ready`, or `failed` with a reason.
4. Once the node is found, its workload kinds are set from the provision's `role`: `general` accepts apps, `build` accepts builds (see [Build node routing](/build-node-routing)). Enrollment itself always starts a node as a plain app node.

A name already used by an enrolled node, or by another provision that has not failed, is rejected with `409`. The name is how step 3 matches a node to its provision.

<Tip>
**Why there is no installing stage**

The status vocabulary includes `installing`, but nothing emits it: the control plane cannot see inside the VM while cloud-init runs. Everything between "booted" and "dialed home" reports as `enrolling`. If a provision sits there for a long time, read `/var/log/cloud-init-output.log` from the provider's console. `APP_NODE_PROVISION_TIMEOUT` (default 20 minutes) marks it `failed` on its own.
</Tip>

### The agent runs from an image

The control plane binary that `install.sh` installs is checked against a published `checksums.txt`. The agent in provisioning is different: cloud-init pulls the container image `ghcr.io/glincker/levelrail-agent`, one tag per release and cosign-signed by the release pipeline. The pull is a plain `docker pull` over the registry's TLS, and cloud-init does not verify the cosign signature before running it. Treat this like any unverified script run on first boot. Later releases also attach a raw agent binary (see [Docker](/docker#without-a-container)), but the provisioning script does not use it.

### Token visibility on the node

The join token and CA fingerprint are container environment variables, so `docker inspect levelrail-agent` on the node shows them while the container exists. Treat a provisioned node as trusted infrastructure, as you would a manually enrolled one.

## Cost

Every provider bills by the hour for as long as the server exists. Levelrail deletes a server on its own only when it created that server and it is of no use: the create failed partway, the node never enrolled within `APP_NODE_PROVISION_TIMEOUT`, or the provider reports the server as errored. Idle elastic build runners are deleted too. See [Server states](#server-states) for how a delete is followed up. `levelrail-cli nodes delete <id>` removes the node record but not the VM, and warns when a cloud server still runs. To stop using a node and its server, [retire it](#retire-a-server).

Azure and GCP also bill for the networking resources created next to the VM: a public IP on Azure, and an external IPv4 address on GCP. These are small but not free.

The size picker shows a live monthly price for Hetzner, DigitalOcean, Vultr and Linode, because each returns it from their APIs. For AWS, Azure and GCP it shows "pricing varies, see provider console", since those catalogs need a separate pricing API that Levelrail does not call. A `build` role node benefits from more CPU and memory.

### Server states

The server list, a server's page, `nodes list`, `nodes get` and the `lifecycle` field of the API show the same state:

| State | Meaning |
| --- | --- |
| `creating` | The provider is creating or booting the server. |
| `enrolling` | The server runs, and its agent has not connected yet. |
| `ready` | The agent is connected and the server takes new apps. |
| `offline` | The agent stopped reporting in. |
| `cordoned`, `draining`, `drained` | Closed for new apps, being emptied, or emptied by a drain that finished. |
| `deleting` | A delete was sent, and the provider has not confirmed that the server is gone. Shows since when and the last answer. |
| `delete_failed` | The server is still there and may be billed. Shows the reason and the command to run. |
| `failed`, `deleted` | The create failed and no server is left on record, or the server is gone. |

An accepted delete is not a finished one. Levelrail keeps the record, the provider's server id and the budget until the provider says that the server does not exist. An error, a refused credential or a different address is never read as gone. Deletes that did not finish are checked again in the background, also after a restart of the control plane, and at most once per `APP_NODE_PROVISION_CREATE_TIMEOUT` (default 3 minutes) after the first try. Failed deletes of build runners follow the build runner interval.

While a delete is accepted but not confirmed, the server stays in `deleting` even if its agent still reports in. The end of a maintenance window or a recovered agent does not open it for apps again.

GCP, Azure and provider plugins identify a server by a name that a later server can take. If such a server never connected and has no recorded address, Levelrail deletes it only when the provider finds it by its provision tag. Otherwise it is shown as `delete_failed`: check the provider console.

For a server in `delete_failed`, choose **Try again** in the dashboard or run `levelrail-cli nodes provisions destroy <provision-id>`. If Levelrail cannot identify the server, delete it in the provider console first, then run the command again.

### Retire a server

```bash
levelrail-cli nodes retire <id>          # shows the plan, changes nothing
levelrail-cli nodes retire <id> --apply  # type the node name to go on
```

It drains the node, checks that nothing is left, then destroys the cloud server. In a script, pass `--apply --confirm <node name> --plan <plan id>`, with the id that the plan prints.

The server is destroyed only when:

- Levelrail created it, the provision is linked to this node, and the node's agent connects from the address the provider gave the server. If the agent reaches the control plane through a proxy, another address or IPv6, the match fails and nothing is destroyed.
- No app, database, model, read copy or replica is on it.
- Its agent answers and lists no container except itself, and no volume whose name starts with `app-` or `db-`.
- The provider confirms the server under its recorded id, with its recorded address. If it answers "not found" or with an error, nothing is destroyed: check the credential and the provider console.

A move leaves the old copy of its data on the server, and those copies count. Retire then stops after the drain. For moved apps it prints the command that removes the copies. Copies of a database have to be removed on the server itself. Then run the same command again.

Other volumes are not listed and do not stop it: `dbcopy-` volumes of old read copies, AI model caches (named like `<prefix>-model-<name>-cache`), and volumes you made by hand. One that is in use shows through its container. These volumes, and files outside Docker, are destroyed with the server, so copy what you need first.

For a server Levelrail did not create, only the node is removed. The machine still runs and may still be billed.

In the dashboard, open a server Levelrail created and choose **Retire server**. It shows what moves where, what is on the disk and which cloud server is deleted; type the server name, and keep the page open while it drains, checks again, destroys and removes the node. It stops at the first doubt, never forces, and leaves leftover volumes for you to remove before you retire again. While the provider is still removing a server, **Check again** finishes it.

### Destroy a server without a drain

```bash
levelrail-cli nodes provisions destroy <provision-id>
```

It names the server (provider, name, id and region) and asks first. The server is deleted only when the provider reports the recorded address for the recorded id. On an error, a missing permission or another address, nothing is deleted and the provision keeps its status, so you can try again. A server without a recorded address is matched by its id alone where the provider never reuses ids. GCP and Azure ids are built from the server name, and a provider plugin does not promise unique ids, so there the linked node's agent must also connect from the address the provider reports. Without that nothing is deleted: delete the server in the provider console, then run the command again.

The node is closed for new apps before the delete is sent. If the provider then fails to delete the server, the node stays closed: open it again with `levelrail-cli nodes uncordon <node-id>`. Once the provider has accepted the delete, uncordon is refused.

The provision becomes `destroyed`, and its budget is released, only when the provider no longer has the server. Levelrail looks for up to 20 seconds (`APP_NODE_PROVISION_DESTROY_WAIT`, every `APP_NODE_PROVISION_DESTROY_POLL_INTERVAL`, default 2 seconds). After that the provision stays `destroying`, and the command exits with code 4, like `nodes retire` does for a server that is still being removed. Run the printed command to check again.

If the provider says "not found" and its credential changed after the create, another account may have answered. Once the provider has accepted the delete, only a change after that counts. Check the console of the original account, then repeat with `--force`.

### Server prices on the costs page

The **Servers** card on the Cost explorer tab gives each server a monthly price:

1. A price you set in [Usage and cost](/usage-and-cost) or in the `advisor.node_prices` setting wins.
2. Without one, a server Levelrail created uses the cloud's list price, recorded when the server was created.
3. With neither, the server is listed as unknown and left out of the totals.

A list price in a currency other than your usage settings is shown as is. It is not converted and not counted in any total.

[Cost budgets](/cost-explorer#budgets) use only your own prices from Usage and cost, never the cloud's list price.

## Known limitations

<AccordionGroup>
<Accordion title="Closing the wizard stops the browser tracking a provision">

The server keeps provisioning. Use `nodes provisions show <id>` or `GET /api/v1/node-provisions/{id}` to follow it. There is no screen yet to reopen the progress view.

</Accordion>
<Accordion title="Azure VMs get no SSH access">

Azure requires a password when no SSH key is supplied, and there is no credential input for one, so a random throwaway password is generated and discarded. The agent enrolls by dialing out, so this does not block provisioning. To SSH into an Azure node, configure access in the Azure console.

</Accordion>
<Accordion title="Azure deletion relies on cascading">

The VM's NIC, public IP and OS disk are created with `deleteOption: "Delete"`, which Azure documents as cascading on VM delete. This was not verified against a real subscription. If it does not behave as documented, a deleted node can leave a NIC and public IP behind.

</Accordion>
<Accordion title="GCP has no federation mode">

Only the service account JSON key is supported. See the GCP tab above.

</Accordion>
</AccordionGroup>

## Troubleshooting

### Provision fails with "creating" status stuck

The cloud provider API call succeeded but the server has not started yet.

Likely cause: the provider is slow to launch the server, or there is a quota or billing issue preventing VM creation.

How to confirm: go to the provider's console (Hetzner, DigitalOcean, AWS, etc.) and check whether a server with the expected name exists. Check `levelrail-cli nodes provisions show <provision-id>` to see the exact status and any error messages.

Fix: wait a few more minutes and re-check. If the server never appears in the provider console, the API call failed even though the response looked successful; delete the provision in Levelrail and check your provider account for quota limits, billing issues, or API token permissions.

### Provision fails with "enrolling" status stuck

The server was created and cloud-init started, but the agent never connected.

Likely cause: Docker is taking a long time to install, cloud-init failed to start the agent, or the agent cannot reach the control plane.

How to confirm: access the server's console or SSH into it (if the provider gives you access) and check `/var/log/cloud-init-output.log` for errors. Also check the agent logs with `docker ps | grep levelrail` and `docker logs` if the container is running.

Fix: if cloud-init failed, the log will name the error (permission denied, network failure, etc.). If Docker installation timed out, wait longer and re-check. If the agent started but could not connect, check that APP_AGENT_ADVERTISE_HOST is set correctly on the control plane (should be the control plane's public hostname or IP, not 127.0.0.1). The provision will timeout after `APP_NODE_PROVISION_TIMEOUT` (default 20 minutes) and report failed with the last known status.

### The provider credential was rejected

The control plane cannot authenticate with the cloud provider.

Likely cause: the credential (API token, access key, or service account key) is invalid, expired, or has insufficient permissions.

How to confirm: go to Settings > Cloud node providers and re-enter the credential to see if a validation error appears. Try to create a provision and check the error message.

Fix: verify the credential matches what [Provider credentials](/node-provisioning#provider-credentials) requires. For API tokens, confirm they have not expired. For IAM access keys, check that they have Compute permissions. Regenerate a new credential at the provider if the old one is invalid, and update it in Levelrail.

### Provision succeeds but the node stays "pending"

The server was created and the agent started, but the control plane did not receive a heartbeat.

Likely cause: APP_AGENT_ADVERTISE_HOST is wrong, or the new node cannot reach the control plane.

How to confirm: SSH into the provisioned node (via the provider's console) and check the agent logs with `docker logs levelrail-agent` or `journalctl -u levelrail-agent`. Look for TLS or connection errors.

Fix: see the [Multi-node troubleshooting](/multi-node#troubleshooting) section under "A node stays in pending status". The root cause is usually APP_AGENT_ADVERTISE_HOST. Set it to the control plane's public hostname or IP (the one the nodes can reach from outside), restart the control plane, and reenroll the node with a new join token.

Still stuck? Check your provider's VM console for cloud-init logs, or run `levelrail-cli nodes provisions show <provision-id>` and attach the output to an issue on [GitHub](https://github.com/glincker/levelrail/issues).

## What was not tested

This feature was built without real cloud accounts. The provider clients in `internal/provision` are tested against fake HTTP servers for Hetzner, DigitalOcean, Azure and GCP, and against a hand-written fake of the narrow EC2 interface for AWS. Azure and GCP were never run against a real subscription or project, so their full resource chains are unverified end to end. AWS default-VPC lookup, image resolution, security group handling, and the STS and ambient-credential paths are only as correct as their fakes.

Before relying on this in production, provision one real node per provider and confirm it reaches `ready`.

## See also

<CardGroup cols={2}>
<Card title="Multi-cloud quickstart" href="/multi-cloud-provisioning">

The three-command version.

</Card>
<Card title="Multi-node" href="/multi-node">

Placement, drain, certificates and the mesh.

</Card>
</CardGroup>

## Import an existing AWS instance

To bring an EC2 instance you already run under Levelrail, connect AWS, list the instances, then mint a join token for one. Nothing is changed on the instance: Levelrail never connects to it, you run the printed command there.

```bash
levelrail-cli nodes providers connect --provider aws --method assume_role --role-arn arn:aws:iam::123456789012:role/levelrail --use-ambient-credentials
levelrail-cli nodes providers test --provider aws
levelrail-cli nodes providers servers --provider aws --region us-east-1
levelrail-cli nodes import --provider aws --instance-id i-0abc1234def567890 --name web-1
```

`servers` lists running and stopped instances. On AWS, `--region` queries that region directly (checked against the account's regions); without it the region the provider was connected with is listed. Other providers list their whole account and `--region` filters it. `import` prints a single-use join token and the agent install command. Run the command on the instance (over your own SSH session) and the node appears once its agent sends a heartbeat.

## Scale in idle nodes (dry run)

Scale-in is dry run only in this release: it reports idle nodes and never destroys one. Turn on `nodes.scale_in` (off by default) and set `nodes.scale_in_idle_minutes` (default 60) in runtime settings. A node is reported with a `would_destroy` audit event when Levelrail created it, it carries the label `autoscale=on`, it has run no apps or databases for the idle time, it is not the last node in its pool, it is not the control plane, and no volume move involves it. The event includes the node's monthly price when one is set.

```bash
levelrail-cli nodes scale-in --dry-run
```

The command prints the candidates and the monthly saving. It also works with `nodes.scale_in` off, so you can look before you enable the events.
