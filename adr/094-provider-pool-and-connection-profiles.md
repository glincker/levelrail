# ADR 094: Provider pool (adopt existing VPS machines as nodes) and portable connection profiles

Status: Proposed (2026-12-06). Not yet reviewed by the owner. Hostinger first; Oracle and AWS through their existing drivers.

## Context

### Problem

1. A user who already rents VPS machines (Hostinger first, other providers later) has to add each one by hand: find the IP, paste a private key or password into the SSH add-node form, confirm the host key. The provider account already knows every machine, its state, region, size and addresses.
2. Nothing tells the user when a machine that backs a node was stopped, suspended or deleted at the provider. The node just goes offline and the cause has to be found in the provider panel.
3. Operators run more than one Levelrail instance (dev and production). The description of how to reach a machine (host, port, user, pinned host key, labels, which credential) has to be retyped on each instance, and there is no safe way to move a machine from one instance to another.

### What exists (read in this tree on `release/v1.6.2`, 2026-12-06)

- **Cloud accounts** (`internal/store/cloud_accounts.go`, `internal/api/cloud_accounts.go`, `routes_cloud_accounts.go`): several named accounts per provider, `Config` JSON with no secrets, `CredentialRef` naming an `internal/secrets` service, a `verify` route, team scoping, and per-resource grants through `requireCloudAccess(db, "view"|"operate"|"build"|"delete", ...)`. The legacy single token per provider (`/api/v1/node-providers`) is mirrored as a `<provider>-default` account.
- **Instance drivers** (`internal/provision/instance.go`): the optional `InstanceManager` interface (`ListInstances`, `DescribeInstance`, `InstanceAction`, `ResizeInstance`, `SetInstanceTags`, `TerminateInstance`, `InstanceEvents`), a neutral `Instance` row with a folded `InstanceState` plus `RawState`, and a `CapabilityMatrix` of verbs so the UI hides what a driver cannot do. AWS, Oracle, DigitalOcean and Hetzner implement it today. `cloud_instances.go` serves list, detail, events and power actions per account, with an audit row per action.
- **Node provisioners** (`internal/api/node_provision.go`): `NodeProvisioner` (regions, sizes, create, get, delete) built by `defaultNodeProvisionerFactory` for hetzner, digitalocean, vultr, aws, azure, gcp and oracle. `node_provider_resources.go` already has a per provider read cache with a TTL and a minimum refresh gap, and `annotateResources` marks which listed servers are already nodes.
- **SSH provisioning** (`internal/sshprovision`, `internal/api/node_ssh_provision.go`): `Provision(ctx, creds, params, onEvent)` installs Docker when missing, opens firewall ports, installs the agent and joins it over mTLS with a 30 minute join token; `ScanHostKeys` and the pending host key flow (migration 3427) pin the host key before any credential is sent. Credentials are supplied per call (key or password); there is no installation wide SSH key today.
- **Node record** (`internal/store/nodes.go`): `Region`, `Provider`, `Zone` exist as failure domain labels only. Nothing links a node to a provider machine id.
- **Installation signer** (`internal/auditanchor/sign.go`, `internal/edsig`): one Ed25519 key per install with `SignDomain(domain, body)` and `edsig.VerifyDomain`; the anchor domain is reserved, other domains are allowed.
- **As code** (`internal/iac`): document kinds including `KindCloudAccount` (validate only behind the experimental cloud flag), and `internal/stacksync` for opt in git sources.
- **Cloud connections** (`internal/cloudconn`): an older read only health probe model (`Provider` with `Check` and `ListRegions`). It does not list machines and is not extended here.
- No Hostinger code exists anywhere in the tree.

### Hostinger API facts (official OpenAPI 5.6.0 and the live catalog, read only, no calls against a real account)

Bearer token from hPanel. `GET /api/vps/v1/virtual-machines` returns a plain array with id, hostname, state (16 values from `initial` to `destroyed`), `actions_lock`, data center id, plan, cpus, memory, disk, ipv4 and ipv6 lists, template (OS) and `firewall_group_id`. Per VM: `start`, `stop`, `restart` return an Action to poll at `.../actions/{id}`; `ssh-keys` list, add (raw OpenSSH strings, installed for root) and remove; metrics; backups list; docker projects list. Firewalls: create, get, rule create, update, delete, replace all, activate and deactivate per VM, sync, delete; the default policy drops inbound and a rule change leaves the firewall unsynced until `sync`. `GET /api/vps/v1/data-centers` is a cheap read for token validation. Post install scripts (48 KB, run once after install) exist, but only `setup` and `recreate` run them, and both wipe the disk. The owner's account has no VPS today, so every Hostinger behavior below is spec based until a real machine exists.

## Decision

**Extend the cloud accounts model and the `internal/provision` driver family. Do not add a second provider abstraction.** A provider in the pool is a cloud account whose driver implements `InstanceManager` plus two new optional interfaces. A new small package, `internal/providerpool`, owns inventory, node matching, adoption jobs and disappearance detection; it calls drivers only through interfaces and knows no provider by name.

### 1. Driver shape

The six operations the owner listed map onto what exists, plus two optional interfaces in `internal/provision`:

| Pool operation | Interface | Status |
| --- | --- | --- |
| ValidateToken | the existing account `verify` path (one read only call; Hostinger uses `GET /data-centers`) | exists, Hostinger adds a case |
| ListMachines | `InstanceManager.ListInstances` | exists |
| GetMachine | `InstanceManager.DescribeInstance` | exists |
| Power | `InstanceManager.InstanceAction` (start, stop, reboot) | exists |
| AddSSHKey | new `KeyInstaller { AddSSHKey, ListSSHKeys, RemoveSSHKey }`, verb `ssh_keys` | new |
| FirewallSync | new `FirewallSyncer { FirewallState, SyncFirewall }`, verb `firewall_sync` | new |

Capability flags stay the `CapabilityMatrix`: a driver lists the verbs it supports and the dashboard, CLI and API hide the rest. Two fields are added to `Instance`: `OS` (template name) and `IPv6`, both optional. A Hostinger driver (`internal/provision/hostinger*.go`) implements `InstanceManager` (resize, tags and terminate report unsupported), `KeyInstaller` and `FirewallSyncer`, and satisfies `NodeProvisioner` with regions from `/data-centers`, an empty size list and `ErrUnsupported` for create and delete. Oracle and AWS keep their drivers; they gain `KeyInstaller` only where their APIs can inject a key into a running machine (AWS through EC2 Instance Connect or SSM is an open question, see below). Until then an Oracle or AWS machine is adopted with the user supplied key, the same as today's SSH form.

### 2. Accounts and tokens

A Hostinger account is a `cloud_accounts` row with `provider = "hostinger"`, `auth_method = "static"`, `Config` holding only a label, and the token in `internal/secrets` under the service named by `CredentialRef`. Several accounts per provider already work. The token is write only on every surface: the API never returns it, the CLI reads it from stdin or a prompt (never a flag), and the dashboard field is a password input that shows "stored" after save. Validation is one read only call before the row is saved; a 401 or 403 maps to a fixed message, never the provider body. Revoke is the existing `DELETE /api/v1/cloud-accounts/{id}`, which deletes the secret; the pool marks every linked node "account removed" instead of touching the nodes.

### 3. Inventory and refresh

`providerpool.Inventory` lists machines per account through the existing read cache shape (TTL plus minimum refresh gap, `node_provider_resources.go`), on demand (`?refresh=1`) and on a background interval from runtime settings. Each row is matched to a node by the stored link (below) first and by public IPv4 or IPv6 second, and reports `node_id` and node health next to the provider state. Rate limits: a 429 sets `retry_after` from the `Retry-After` header and the refresh is skipped, not retried in a loop.

### 4. Link between a node and a machine

A new table `node_provider_links` (migration 3441): `node_id`, `account_id`, `provider`, `machine_id`, `last_seen_at`, `missing_since`, `last_state`, `profile_id`. This is the only new place the provider fact lives; `nodes.Provider` and `Region` keep their current meaning as placement labels and are filled at adoption the same way the cloud path fills them.

### 5. Adoption reuses SSH provisioning

`POST /api/v1/cloud-accounts/{id}/machines/{mid}/adopt` creates one job:

1. Refuse unless the machine state folds to `running`, `actions_lock` is `unlocked`, it has a public address, and it is not already linked.
2. Ensure the **installation adoption key**: an Ed25519 SSH keypair minted once per install, the private half in `internal/secrets`, the public half readable at `GET /api/v1/provider-pool/ssh-key` so a user can also paste it by hand.
3. `AddSSHKey` through the driver (Hostinger: `POST .../ssh-keys`, which installs for root). Audit `provider.machine.ssh_key_added`.
4. `ScanHostKeys`, then the existing pending host key flow: the user confirms the fingerprint unless a connection profile already pins one. No provider exposes the host key through its API, so this is trust on first use with a human check, the same as the SSH form today.
5. Call the existing `SSHProvisioner.Provision` with the adoption key and user `root`, unchanged: Docker if missing, firewall ports, agent join over mTLS. The job reuses `ssh_node_provisions` for progress and log, so the existing progress UI and `levelrail-cli nodes ssh-provisions` show it.
6. On success write the link row, then `RemoveSSHKey` when the runtime setting says so (default on: the agent dials out over mTLS and needs no inbound SSH).

Bulk adopt queues jobs and runs exactly one at a time per instance. A failure stops only that machine; the queue continues and the report lists each result.

### 6. Lifecycle where verified

- **State next to health.** Node list and detail show the provider state from the latest inventory and the link's `last_seen_at`.
- **Power.** Start, stop and restart go through the existing `POST /api/v1/cloud-accounts/{id}/instances/{iid}/actions` with the `operate` grant and the existing audit row. Stop and restart of a machine that backs a node are destructive for its workloads: the API requires an explicit `confirm` field naming the node, and an agent token passes through the existing agent approval gate. The pool never powers anything on its own.
- **Firewall sync.** `SyncFirewall` writes the node's required inbound ports (the same list `sshprovision` opens on the host) to the provider firewall assigned to that machine and calls sync. It only adds and updates rules it created (tagged by name prefix) and never activates a firewall on a machine that has none, because the default policy drops all inbound, including SSH. Manual action only in this ADR.
- **Disappearance.** When a linked machine is missing from a successful listing for N consecutive refreshes (runtime setting), or reports `destroying`, `destroyed` or `suspended`, the link gets `missing_since` and the node gets a warning ("machine not found at provider"). A failed listing (network, 401, 429) never counts as a miss. Nodes are never removed, cordoned or drained automatically; the user decides.

### 7. Connection profiles

A **connection profile** is the portable, shareable description of how to reach and provision a machine or provider account: name, host, port, user, pinned host key fingerprint, labels, provider reference (`hostinger`, `oracle`, `aws`, `ssh`), provider account id and machine id where relevant, and the **name** of the credential to use. It never holds a secret value. Profiles live in `connection_profiles` (migration 3442), are created automatically on adoption and by hand for plain SSH hosts, and the SSH add node form can start from one.

**Profile is not membership.** An agent reverse dials exactly one control plane with one mTLS identity, so a machine is a node of one instance at a time. A profile can exist on many instances; membership exists on one. Each profile shows `holder`: the install key id (`edsig.KeyIDOf`) of the instance that currently holds the node, or empty. The holder is status, never part of the exported spec.

**Export and import.** `GET /api/v1/connection-profiles/export` returns a bundle (JSON, one entry per profile) signed with `Signer.SignDomain("levelrail-connection-profile-v1", body)`. Import verifies the signature and shows the signer key id; the importing instance asks the user to trust that key once (pinned in a `trusted_instances` table in migration 3443). Secret values never travel in a signed bundle. An optional encrypted bundle carries named secrets only when the user sets a passphrase (Argon2id key derivation and an AEAD; the format is the slice 7 reviewer's call), and import writes them into the local secret store under the same names. A profile's credential name that does not resolve locally shows "credential missing" instead of failing.

**As code.** A new `ConnectionProfile` document kind in `internal/iac`, with the same fields as the export minus status. It validates that no field looks like a secret value (private key header, token shaped strings) and rejects the document if one does. It can live in a repo and flow through the existing apply and git sync paths; it creates or updates profiles only and never adopts a machine.

**Claim and release handoff.** Moving machine M from instance A to instance B:

1. On A: `release` cordons and drains the node through the existing drain path, revokes the node certificate, removes A's adoption key from the machine where the driver can, clears the link, and returns a **release record** signed with domain `levelrail-node-release-v1` naming the machine, the profile, A's key id, B's key id and an expiry (runtime setting, default 15 minutes).
2. On B: `claim` verifies the record against A's pinned key, checks it names B and is unexpired, then runs adoption (section 5). The new agent identity replaces A's on the host, so A's node stays offline even if step 1 was skipped.
3. Without a release record, `claim` refuses. `claim --force` exists for a dead instance A: it requires typing the node name, writes an audit row, and warns that if A is still alive A will see the node offline and its own failure policy will act. B cannot verify that A is gone; this is stated in the confirm text.

### 8. What stays out

- Placement and the reconciler are unchanged. The pool adds and describes nodes; no provider specific code enters `internal/reconcile` or placement.
- No machine creation, `setup`, `recreate`, purchase or plan change on Hostinger. These wipe or bill.
- The post install script "install the agent on first boot" path is out of this ADR's build. It only runs on `setup` or `recreate`, which wipe the disk. If it is built later it must create the script with a short lived join token, run the setup, and delete the script immediately, so the token is never left in a listed script.
- Hostinger metrics, backups and docker projects lists are not used.
- Firewall activation on a machine with no firewall, and automatic firewall sync.
- Any automatic node removal.
- `internal/cloudconn` is not extended.

## Alternatives rejected

- **A new `providerpool.Provider` interface with its own account table.** Duplicates cloud accounts, grants, team scoping, the read cache and the instance routes, and gives Oracle and AWS two drivers each. Rejected in favor of optional interfaces on the existing drivers.
- **Extend `internal/cloudconn`.** Its contract is "read only, no changes in the account", and it stores only a health class. Power, key injection and firewall sync would break that contract.
- **Adopt with a user supplied key only, no provider key injection.** Works today through the SSH form and stays the fallback, but it is the friction this ADR removes.
- **Auto remove or auto cordon a node whose machine disappeared.** A listing glitch or a short suspension would evict workloads. Warnings only.
- **Put the provider machine id on `nodes`.** Mixes provider facts into a table placement reads. A separate link table keeps the reconciler untouched.
- **Share membership across instances (one agent, two control planes).** The agent has one identity and one dial target by design. A signed release and claim is simpler and auditable.
- **Profiles carrying secrets in the signed bundle.** A signature proves origin, not confidentiality. Secrets travel only under a user passphrase.

## Security

- Tokens: write only, stored in `internal/secrets`, resolved only inside the driver call, never logged, never in errors (fixed message table, as `sanitizeProviderErr` does today).
- Adoption key: one per install, private half only in the secret store, removed from machines after adoption by default. Rotation re-mints the key and does not touch adopted nodes (they no longer hold it).
- Host keys: never skip the pin. A profile's pinned fingerprint wins over a fresh scan; a mismatch stops the job.
- Abilities: account create, update, delete and adopt need root (as cloud accounts do today); inventory reads use the `view` cloud grant; power uses `operate` plus the confirm field; firewall sync uses `build`; profile export needs root because it reveals hosts and labels; encrypted export needs root plus a fresh re-auth.
- Bundles: signature verified before any field is read into the store; size capped by runtime setting; unknown fields rejected; import never adopts.
- Release records: domain separated signature, bound to both key ids and an expiry, single use (the record hash is stored on B).
- Provider responses are untrusted: hostnames and template names are length capped and rendered as text.

## Failure modes

| Failure | Behavior |
| --- | --- |
| Token revoked at the provider | verify and refresh return `auth_failed`; links keep their last state; no node warnings from that account |
| 429 | refresh skipped until `Retry-After`; on demand refresh returns 429 with the wait |
| `actions_lock` locked | adopt and power refused with "provider is busy with this machine" |
| Key added, SSH then fails | job fails, key removal is attempted and audited; the machine stays unlinked |
| Provision fails after the agent joined | the existing SSH provision failure path applies; the link is written only after the node record exists |
| Machine listed twice by IP across accounts | match by link first; ambiguous IP matches show "possible match" and are never auto linked |
| Machine missing for N refreshes | node warning, never removal |
| Release record expired | claim refused, release again |
| Instance A alive during a forced claim | A sees the node offline; its own failure policy acts; audit on both sides |

## What cannot be verified locally

- Every Hostinger call. The owner's account has no VPS, so list, key add, power, actions and firewall behavior are from the spec and the live catalog only. VM list paging beyond 50 machines and the exact error for a locked machine are not documented.
- Whether Hostinger's key add reaches a running machine immediately or needs a restart. The spec says keys go to root; timing is unknown.
- AWS and Oracle key injection into a running machine.
- The release and claim flow across two real instances and a real host.
- Firewall sync against a real provider firewall that also carries user rules.

## Testing plan

- A fake Hostinger server (`internal/provision/hostingerfake`, `httptest`) serving the verified paths with fixtures for every state, 401, 422, 429 with `Retry-After`, a locked machine, and an action that moves from `sent` to `success`. Driver tests run only against it.
- `providerpool` unit tests with a fake driver and fake store: match by link then IP, N miss rule, failed listing does not count, bulk queue runs one at a time, key removal after success and after failure.
- API tests: token never in any response or log line (scan the recorded output), abilities per route, confirm field on power, adopt refused for wrong states.
- Bundle tests: tamper, wrong domain, untrusted key, oversized, secret shaped field rejected; passphrase bundle round trip and wrong passphrase.
- Release and claim: two in process signers, expired, wrong target, replay.
- Real host proof once the owner has a Hostinger VPS: adopt one machine end to end, power cycle, delete it at the provider and watch the warning. Oracle proof on the existing test tenancy for adoption with a supplied key.

## Slices

Thresholds and intervals come from runtime settings seeded by env (env only seeds defaults):

| Setting | Env seed | Default |
| --- | --- | --- |
| Inventory refresh interval (0 off) | `APP_PROVIDER_POOL_REFRESH_INTERVAL` | 5m |
| Minimum gap between on demand refreshes | `APP_PROVIDER_POOL_MIN_REFRESH_GAP` | 30s |
| Consecutive misses before a warning | `APP_PROVIDER_POOL_MISSING_AFTER` | 3 |
| Remove adoption key after success | `APP_PROVIDER_POOL_REMOVE_KEY_AFTER_ADOPT` | true |
| Provider call timeout | `APP_PROVIDER_POOL_CALL_TIMEOUT` | 20s |
| Release record lifetime | `APP_NODE_RELEASE_TTL` | 15m |
| Profile bundle size cap | `APP_PROFILE_BUNDLE_MAX_BYTES` | 1048576 |

Adoption reuses `APP_SSH_NODE_PROVISION_TIMEOUT`.

1. Hostinger driver and fake server (`internal/provision/hostinger*.go`, `hostingerfake`), `KeyInstaller` and `FirewallSyncer` interfaces, new verbs, factory case. No routes.
2. Hostinger accounts: provider in cloud accounts, verify, CLI `levelrail-cli providers add|list|verify|rm`. Security sensitive.
3. Inventory and links: migration 3441, `internal/providerpool` inventory and matching, refresh loop, `GET .../machines`, CLI `providers machines`, runtime settings.
4. Adoption: adoption key, adopt and bulk adopt jobs over `sshprovision`, CLI `providers adopt`. Security sensitive.
5. Lifecycle: provider state on nodes, disappearance warnings, power confirm field, firewall sync. Power and firewall are security sensitive.
6. Dashboard: accounts, machines table, adopt and bulk adopt, node warnings (in `web/src/components/cloudAccounts`).
7. Connection profiles: migrations 3442 and 3443, signed export and import, passphrase bundle, `ConnectionProfile` iac kind, CLI `providers profiles ...`. Security sensitive.
8. Release and claim handoff, CLI `providers release|claim`. Security sensitive.

Slices 2, 4, 5, 7 and 8 get an independent review before merge. Slices 1 and 2 can run in parallel; the rest are sequential because they share `internal/providerpool` and the routes file.

## Consequences

- Hostinger becomes a first class provider for existing machines without purchase or creation support, which is a deliberate limit, not a gap to hide in the UI (the create button is simply absent through the capability matrix).
- Every driver can opt into key injection and firewall sync one interface at a time; nothing else changes for providers that do not.
- One new long lived secret per install (the adoption key) and one new signing domain pair.
- The node list grows two columns (provider state, warning) fed by a background loop that makes provider calls on an interval; the interval is a runtime setting and 0 turns it off.
- Moving a machine between instances becomes an audited two step action instead of a manual reinstall.

## Open questions

1. Remove the adoption key after success by default (proposed yes), or keep it for later SSH repair?
2. Should stop and restart of a node backed machine require the human approval queue even for root sessions, or is the confirm field enough?
3. AWS key injection: EC2 Instance Connect (temporary key, no persistence) or SSM, and is the new permission acceptable in the AWS link kit?
4. Passphrase bundle format and KDF parameters: accept the slice 7 reviewer's choice, or fix them here?
5. Hostinger firewall: only sync an existing assigned firewall (proposed), or offer to create and activate one after an explicit SSH rule check?
6. Should profiles sync through git automatically on apply, or only on explicit `providers profiles import`?
