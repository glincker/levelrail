---
title: "Multi-node: adding and managing nodes"
tag: "Beta"
description: Enroll additional nodes, manage placement and health, migrate apps with their volumes, and configure the WireGuard mesh.
"og:url": "https://docs.levelrail.com/multi-node"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/wireguard/default.svg" alt="WireGuard" title="WireGuard" width="24" height="24" /></span></div>

Add more servers and run apps and databases on them. A single server needs none of this. The shortest path is one command on the control plane, which prints the command to run on the new machine:

```bash
levelrail-cli nodes add --name w2 --mesh
```

Read [Enrolling a second node](#enrolling-a-second-node) first: a remote node needs `APP_AGENT_ADVERTISE_HOST` set.

Everything on this page is optional. A fresh install runs entirely on the control plane's own local node, and nothing here has to be touched to make it work.

In the dashboard, **Settings > General > Multi-server** collects the settings that matter past one server: the address agents dial, the private network, the failure policy of each added server, and how long earlier data is kept after a move. A value set from the environment is labeled where the API reports it. The control plane wide failure default is set only by `APP_NODE_FAILURE_MODE`.

## What this covers

| Task | Where |
| --- | --- |
| Add a worker (token, SSH, or cloud) | [Enrolling a second node](#enrolling-a-second-node) |
| Check whether a node is healthy | [Node health and heartbeat](#node-health-and-heartbeat) |
| Take a node out of rotation | [Cordon, drain, uncordon](#cordon-drain-uncordon) |
| Move an app or database | [Verified moves](/node-placement-and-moves#verified-moves) |
| Mix x86_64 and arm64 servers | [CPU types](#cpu-types) |
| Decide what happens when a server dies | [Failover is off by default](#failover-is-off-by-default) |
| Control where things run | [Labels and placement selectors](/node-placement-and-moves#labels-and-placement-selectors) |
| Turn on cross-node networking | [WireGuard mesh and internal DNS](/node-mesh#wireguard-mesh-and-internal-dns) |
| Fix an expiring or expired agent certificate | [Agent certificates: renewal and re-enrollment](/node-security-and-upkeep#agent-certificates-renewal-and-re-enrollment) |

<Note>
The platform is single-node-first. The dashboard node picker only renders once a node besides the local one exists. A `node_id` of the empty string is a real, permanent value meaning "the local node". Auto-placement only picks a remote node when one is registered, schedulable and online.
</Note>

## Enrolling a second node

Enrollment exchanges a one-time join token for a client certificate. The agent dials out to the control plane, and the control plane never initiates a connection. For a cloud server created for you, see [Node provisioning](/node-provisioning). To have the control plane set up a machine over SSH, see [Enrolling over SSH](#enrolling-over-ssh-instead-of-by-hand).

<Warning>
Set the advertise host first. Before enrolling a real (non-local) node, set `APP_AGENT_ADVERTISE_HOST` on the control plane to the host or IP the remote agent uses in `APP_CONTROL_PLANE_ADDR`. With the mesh on it must be an IP address, not a hostname: WireGuard does not resolve names. Creating a join token with `mesh: true` (Add node with the mesh selected) is refused with a 400 naming `APP_AGENT_ADVERTISE_HOST` while it is a hostname; without the mesh a hostname is fine. It defaults to `127.0.0.1`, which only matches a single-machine test. With a mismatch, enrollment still succeeds (the first certificate exchange pins the CA fingerprint, not the hostname) and the node appears in `nodes list`, but its session then fails TLS hostname verification on every attempt and the node stays `pending` forever.
</Warning>

```mermaid
graph LR
    A["Mint join<br/>token"] --> B["Agent runs<br/>with token"]
    B --> C["Agent exchanges<br/>token for cert"]
    C --> D["Agent dials<br/>control plane"]
    D --> E["Heartbeat<br/>established"]
    E --> F["Node<br/>online"]
```

<Steps>
<Step title="Mint a join token">

<Tabs>
<Tab title="Dashboard">

Open the Nodes page and click **Add node**. The dialog pre-fills the advertise address the agent certificate covers, pre-selects the mesh when it is on, and offers Docker, Podman and binary tabs with copy buttons, plus the expiry time. Rootful Podman needs `sudo systemctl enable --now podman.socket` once on the new machine.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli nodes join-token
# or, in one command that also prints the enroll command:
levelrail-cli nodes add --name w2 --mesh
```

A token you no longer need (a leaked command, an abandoned setup) can be revoked before it expires. The Nodes page lists unused tokens with a Revoke button, or use `levelrail-cli nodes join-tokens` and `levelrail-cli nodes revoke-join-token <id>|--all`. Nodes that already enrolled are not affected.

</Tab>
<Tab title="API">

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" \
  https://control-plane.example.com/api/v1/nodes/join-tokens
```

</Tab>
</Tabs>

The token is single use and is returned in plaintext exactly once, because the server stores only its hash. It is valid for 15 minutes by default (`APP_NODE_JOIN_TOKEN_TTL`, clamped to 1 minute through 24 hours). If it expires unused, mint a new one. Tokens cannot be renewed.

The request body is optional:

| Field | Meaning |
| --- | --- |
| `control_plane_addr` | `host:port` the agent dials. |
| `node_name` | Lowercase letters, digits and dashes, starting with a letter. |
| `mesh` | Join the WireGuard mesh. |

When the server knows or was given the control plane address, the response carries `join_commands` with a ready-made `docker` command and `binary` command.

</Step>
<Step title="Run the agent on the new machine">

<Tabs>
<Tab title="Docker">

The agent image runs as root on purpose: it drives `/var/run/docker.sock` (root-equivalent on the host anyway) and creates a WireGuard device for the mesh.

```bash
sudo mkdir -p /var/lib/levelrail-agent-data && sudo chmod 700 /var/lib/levelrail-agent-data
docker run -d --name levelrail-agent --restart unless-stopped --network host \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v /var/lib/levelrail-agent-data:/var/lib/levelrail-agent-data \
  -e APP_CONTROL_PLANE_ADDR=controlplane.example.com:9443 \
  -e APP_JOIN_TOKEN=<token from step 1> \
  -e APP_CA_FINGERPRINT=<ca fingerprint from step 1> \
  -e APP_NODE_NAME=worker-1 \
  -e APP_AGENT_IDENTITY_FILE=/var/lib/levelrail-agent-data/identity.json \
  ghcr.io/glincker/levelrail-agent:latest
```

Add `--user 0:0` for images older than `v0.2.0-beta.16`, which defaulted to a non-root user that could not write into a root-owned directory.

</Tab>
<Tab title="Binary or package">

Install the `.deb` or `.rpm` packages attached to releases after `v0.2.0-beta.15` (see [Docker: without a container](/docker#without-a-container)), or run the binary as root. Releases before `v0.2.0-beta.16` have no agent binary asset, so use the image or a later release.

```bash
sudo APP_CONTROL_PLANE_ADDR=controlplane.example.com:9443 \
APP_JOIN_TOKEN=<token from step 1> \
APP_CA_FINGERPRINT=<ca fingerprint from step 1> \
APP_AGENT_IDENTITY_FILE=/var/lib/levelrail-agent/identity.json \
./levelrail-agent-linux-amd64
```

</Tab>
</Tabs>

| Variable | Meaning |
| --- | --- |
| `APP_CONTROL_PLANE_ADDR` | `host:port` of the control plane's agent gRPC listener. Required. |
| `APP_JOIN_TOKEN` | The token from step 1. Single use. |
| `APP_CA_FINGERPRINT` | The control plane's CA fingerprint, shown next to the token. Required: the agent refuses to enroll, and never sends the token, unless the control plane's certificate chains to this CA. To trust whatever answers at the address on first use anyway, set `APP_ALLOW_UNPINNED_ENROLL=1` (not recommended). |
| `APP_NODE_NAME` | Optional. Defaults to the machine hostname. |
| `APP_AGENT_IDENTITY_FILE` | Where to save the identity, mode `0600`. Default `./levelrail-agent-identity.json`. |

On first run the agent generates its own private key, sends only a certificate signing request with the join token, and saves the signed certificate, its key and the control plane's CA certificate locally. The private key never leaves the machine. On later runs it skips enrollment and reconnects with the saved certificate, which it renews on its own (see [Agent certificates](/node-security-and-upkeep#agent-certificates-renewal-and-re-enrollment)).

The agent checks that the identity directory is writable before it sends the token. If it is not, it exits naming the directory and says the token was not used, so you can fix permissions and retry with the same token.

</Step>
<Step title="Confirm it registered">

```bash
levelrail-cli nodes list
```

The node appears as soon as enrollment is saved, `pending` until its first heartbeat, then `online`.

</Step>
<Step title="Use it for placement">

Once connected, the node is a normal placement target. Pick it in an app or database create form, move an existing resource onto it, or let [auto-placement](/node-placement-and-moves#resource-aware-placement-auto-placement) send new resources there.

A node accepts app workloads by default but not build workloads. See [Build node routing](/build-node-routing) to enable builds.

</Step>
</Steps>

<Accordion title="Node stuck in pending (never connected)">

A node `pending` for more than five minutes (`APP_NODE_PENDING_STALE_AFTER`) is flagged "Never connected" in the dashboard, and `nodes list` prints `pending (never connected)` with the next step. The token was spent but the agent never opened a session, so it cannot be retried.

1. Check the agent logs on the host. The usual causes are an unwritable identity directory or a wrong `APP_AGENT_ADVERTISE_HOST`.
2. Click Clean up node on the node page (or run `levelrail-cli nodes delete <id>`). A node that never connects is also removed automatically after `APP_NODE_PENDING_EXPIRE_AFTER` (default one hour, `0` disables), which frees its name.
3. Enroll again with a new token.

</Accordion>

## Enrolling over SSH instead of by hand

Steps 1 and 2 above can be automated: the control plane SSHes into the machine, mints the token and installs the agent for you.

<Tabs>
<Tab title="Dashboard">

Nodes page, **Add node**, then **Connect over SSH**. After the host and port, the **Verify server** step shows the server's host key fingerprints. Confirm one before the credential fields appear. The wizard shows each stage plus a live log tail.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli nodes ssh-provision \
  --host 192.0.2.10 --user root --key-file ~/.ssh/id_ed25519 \
  --name home-server --control-plane-addr controlplane.example.com:9443
```

| Flag | Meaning |
| --- | --- |
| `--key-file` | Private key for key auth (with `--passphrase` if encrypted). |
| `--password` | Password auth instead of a key, prompted without echo. |
| `--port` | Non-default SSH port (default 22). |
| `--role build` | Make it a build node (default `general`). |
| `--host-key-fingerprint SHA256:...` | Pin the host key non-interactively, for scripts. |
| `--insecure-skip-host-key-check` | Skip verification entirely (warned and audited). |

Without a pin flag, the command prints the server's host key fingerprints and asks you to confirm before it reads any credential.

Track a run with `levelrail-cli nodes ssh-provisions show <id>`.

</Tab>
<Tab title="API">

`POST /api/v1/nodes/ssh-provision` accepts a host, port (default 22), username, either a private key (optionally passphrase-protected) or a password, and the server's host key fingerprint. Poll `GET /api/v1/ssh-node-provisions/{id}`, which carries the accumulated install log and the detected OS and architecture.

Status moves through `connecting`, `detecting`, `installing`, `enrolling`, `ready`, or `failed` with a reason.

</Tab>
</Tabs>

What it does in the background:

1. Verifies the host key against the pinned fingerprint, connects, and detects the OS, architecture, and whether Docker and systemd are present. Only Linux with systemd is supported (the same requirement `install.sh` has). An unsupported host fails here with a clear reason before anything is changed.
2. Installs Docker via `get.docker.com` if it is missing.
3. Writes the agent's environment file and a systemd unit, then enables and starts it (the same steps cloud-init runs on a new VM, see [Node provisioning](/node-provisioning)).
4. Confirms the service stays active, surfacing the last `journalctl` lines as the failure reason if it does not.

The SSH credential is held only in memory for this one call and is never written to the database or logged. The join token is written to a root-only (`0600`) environment file on the target host. Tokens minted for SSH enrollment are valid for 30 minutes, and for cloud provisioning 60 minutes, regardless of `APP_NODE_JOIN_TOKEN_TTL`.

### Host key verification

Credentials only go to a server whose host key the operator has seen (trust on first use with explicit confirmation).

<Steps>
<Step title="Read the host keys">

`POST /api/v1/nodes/ssh-provision/preflight` with `{"host": "...", "port": 22}` reads the server's host keys without authenticating: the handshake is aborted right after key exchange, so no username, password or key is sent. It returns each key's type and SHA256 fingerprint, the same format `ssh-keygen -l` prints:

```json
{"host_keys": [{"type": "ssh-ed25519", "fingerprint": "SHA256:..."}]}
```

</Step>
<Step title="Compare with the server">

```bash
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
```

Or use your provider's console output.

</Step>
<Step title="Send the confirmed value back">

Pass it as `host_key_fingerprint` on `POST /api/v1/nodes/ssh-provision`. The install refuses to authenticate to a server presenting any other key, and the failure names both the expected and observed fingerprints. A fingerprint you already know (pinned out of band) works without calling the preflight.

</Step>
</Steps>

The request is rejected with `400` when it carries neither a fingerprint nor `insecure_skip_host_key_check: true`. That explicit opt out accepts any key, returns a warning in `warnings`, and writes a `node_ssh_provision.host_key_skipped` audit entry. The pinned fingerprint is stored with the provision (`host_key_fingerprint`, `host_key_verified`). Both routes need the `root` ability and are audited.

## Node health and heartbeat

<img src="/assets/screenshots/nodes-light.png" alt="Levelrail nodes list showing node health and placement" className="block dark:hidden" />
<img src="/assets/screenshots/nodes.png" alt="Levelrail nodes list showing node health and placement" className="hidden dark:block" />

```bash
levelrail-cli nodes health <id>
```

This calls `GET /api/v1/nodes/{id}/health`: it returns the stored `Heartbeat` condition and re-checks any node-scoped alerts (patch status, disk space, resource usage). A node that enrolled but never connected shows `NeverConnected`, not an error.

### How heartbeats work

A connected agent sends a `Heartbeat` frame up its Session stream at a regular interval (default 15 seconds, `APP_NODE_HEARTBEAT_INTERVAL`, read agent-side). The control plane only touches `last_seen_at` when one arrives, never merely because the stream is still open.

| Failure | What happens |
| --- | --- |
| Graceful disconnect | The agent exits cleanly and the node flips to `offline` immediately. |
| Hard disconnect | The `internal/reconcile/nodehealth` controller compares `last_seen_at` against `APP_NODE_HEARTBEAT_TIMEOUT` (default 45 seconds) on every pass. A node past it that is still `online` flips to `offline` with a `Heartbeat` condition explaining why. |
| Frozen process (for example `SIGSTOP`) | The TCP and TLS connection can stay open indefinitely. The HTTP/2 PING keepalive is the backstop: the transport notices the peer stopped responding, ends the connection, and the hard-disconnect path follows. |

The keepalive is configured with `APP_NODE_KEEPALIVE_TIME` and `APP_NODE_KEEPALIVE_TIMEOUT` (default 10s/10s on the control plane; the agent mirrors this with env vars of the same name).

### What an offline node means for its apps

While a node's agent is down, its containers keep running, because the node's own Docker owns them. What stops is everything that goes through the agent: the control plane cannot manage the node, and when the mesh runs inside the agent (the default with `APP_MESH_ENABLED=1`), the ingress path from the control plane to the node's apps is down too, so those apps are not reachable through ingress.

The app's `Ready` condition says so instead of keeping the last value: it turns `False` with reason `NodeOffline`, and the message names the node and how long it has been offline. `apps status` and `deploys wait` show it. When the agent reconnects the condition returns to its real state without recreating any container.

A change to an app on an offline node never disappears silently. By default deploy, rollback, restart, start and stop return `409` with code `node_offline`, the node name, how long it has been unseen, and the fix: bring the node back, or move the app with `apps move` or `nodes drain`. No deploy attempt is recorded and desired state is not touched. To let the change wait, send `queue_while_offline: true` (deploy and rollback body) or `?queue_while_offline=true` (restart, start, stop); the CLI flag is `--queue-while-offline`.

A **deploy** then waits as a `held` attempt, and so does a build from a git commit, a git push, a scheduled git deploy and an image pushed to the built-in registry, without any flag. The dashboard sends the flag for you.

- The response is `202` with `deploy_id` and `waiting_for_node` (`node`, `expires_at`). The running image and the saved app settings do not change yet.
- When the node is back, the deploy runs within about 30 seconds. These checks run again first: the requester's access, freeze windows, the deploy policy, image signatures and approval rules. In a protected environment the approval request is filed at that moment.
- A newer deploy of the same app replaces the waiting one. A restart does not.
- After `deploy.offline_wait_hours` (default 72, a live setting) the deploy is marked `failed` and the app's deploy notifications are sent.
- Cancel it in the app's banner, in the deploy history or with `apps deploys cancel APP DEPLOY_ID`.
- An override (`override_freeze`, `override_policy`) is refused with `400`, because it only counts for a deploy that runs now. Builds from an uploaded folder do not wait.

A **rollback, restart, start or stop** sent with the flag is saved at once. Its attempt shows as `pending`, never `succeeded`; once the node is back and the app reconciles, the newest queued attempt becomes `succeeded` and older ones `superseded`.

App payloads carry `node_offline: true` while the hosting node is offline, and node payloads carry `offline_since`.

Observed recovery in a live two-node test: about 35 seconds after the agent restarts, and about 60 seconds after a control plane restart.

### The control plane's local node

On the Network page the control plane's own server is always the first card, **This server (control plane)**, whether or not the mesh is on. Apps and databases with an empty placement, or placed on the control plane's own node ID, belong to it. The **Unplaced** card only appears for resources placed on a node ID the control plane does not know.

The local node uses the same health system: it heartbeats itself rather than through gRPC, and is never permanently `online` by fiat. It runs inside the control plane process, so there is no network link to secure and no agent certificate: its node page says so, shows the control plane's own version and platform, and has no certificate, fingerprint, renewal or revoke controls.

<Note>
Cordon is tracked as a separate `schedulable` flag, not a status value. A node can be `online` and cordoned, or `offline` and schedulable.
</Note>

### Connection history

Every node status change (online, offline, cordoned) is recorded, the newest 200 per node. See it on the node detail page's "Connection history" card, or from the CLI:

```bash
levelrail-cli nodes events <id> [--limit N]
```

`GET /api/v1/nodes/{id}/events?limit=N` returns the same list, newest first.

## The server page

Open a server from the Nodes page, or by its name in the canvas [Servers view](/canvas#servers-view). The page holds its status, region, agent and certificate, what it may run, apps and databases on it, mesh, labels and taints, drains, maintenance, **Failure handling**, patches, history, checks and metrics. The control plane's own server has a shorter page.

## Moving things between servers

Every move can be previewed first: `levelrail-cli nodes move app <name> --to <node-id> --dry-run`, or the dialog in the dashboard. The canvas [Servers view](/canvas#servers-view) (beta) also lets you drag an app or database onto another server. A preview changes nothing. See [verified moves](/node-placement-and-moves#verified-moves).

## CPU types

Servers can mix x86_64 (`amd64`) and arm64.

- An app image that Levelrail built runs on one CPU type. A move to a server with a different one is refused with the reason, and automatic target choice skips those servers. `APP_PLATFORM_MISMATCH=warn` turns this off.
- An image from a public registry is looked up when your servers have different CPU types. Automatic placement, replica spread, drains and failover skip servers it has no build for and say why. Servers or images whose CPU type is not known, such as images in private registries, are never skipped for this.
- Every image is checked again when it starts. It is refused when it does not match the server and the server has no emulation.
- Database files are not copied across CPU types, including a database kept in an app's own volumes. See [tuning and guarantees](/node-placement-and-moves#tuning-and-guarantees).

## What runs only on the control plane server {#control-plane-only}

A second server runs apps and builds, but the agent does not do everything yet. The server page says so, and these stay on the control plane server:

- Threat scanning and its actions, login review, kernel fault log.
- Storage pools and scrub, disk self-tests (SMART history is still recorded from the agent report), disk growth.
- NVIDIA toolkit install and Docker Engine updates.
- App runtime options `stop_signal`, `tty`, `logging`, `mem_reservation` and `cpu_shares`. The API returns them in `not_applied` for an app placed on another server, and `apps runtime` prints the list. `no_new_privileges: false` is refused there.
- Compose `networks` with a subnet, an alias or a fixed address. A deploy to another server is refused, see [Networks](/compose-apps#networks).

## Failover is off by default

If a server stops responding, nothing moves by itself. Turn a policy on per server in the **Failure handling** card on its page, or with `levelrail-cli nodes failure-policy set <id> --mode notify|auto`. Even in `auto`, databases and apps with volumes wait for your decision. See [when a node stays unreachable](/node-placement-and-moves#when-a-node-stays-unreachable-beta).

## Cordon, drain, uncordon

**Cordon** marks a node unschedulable for new placements without moving anything already running. **Drain** moves everything off the node, using the same [verified moves](/node-placement-and-moves#verified-moves) described below.

```bash
levelrail-cli nodes cordon <id>
levelrail-cli nodes uncordon <id>
levelrail-cli nodes drain <id> [--target <node-id>] [--wait]
levelrail-cli nodes drains <id>
```

### Cordon / uncordon

`POST /api/v1/nodes/{id}/cordon` and `.../uncordon` are idempotent. A cordoned node is excluded from auto-placement and refused as an explicit placement target (`400`).

Uncordon also undoes a drain: the node takes new apps again in one step. Apps that the drain moved away do not move back by themselves. Bring them back with `levelrail-cli nodes undrain <id> --bring-back`. Uncordon is refused with `409` while the cloud server of the node is being deleted. See [Server states](/node-provisioning#server-states).

In the dashboard, the server's drain history has a **Bring back** button (root ability). It first lists what will move, what has to stop and copy its data, and what is skipped because it was deleted, is already back or has moved again. It then reopens the server and moves one item at a time, databases first, and stops at the first failure.

### Drain

`POST /api/v1/nodes/{id}/drain?target_node_id=` starts a drain job and returns `202` with a `NodeDrain`. The node is cordoned immediately, and a second drain on a node that is already draining returns `409`.

| Aspect | Behavior |
| --- | --- |
| Order | Databases move first, then apps. Keeping an app on its database's node needs the decision engine. |
| With `--target` | Everything goes to the specified node. |
| Without `--target` | Each resource goes to the least loaded eligible node. |
| Execution | Each resource is a verified move, run one after another. |
| On failure | The drain stops at the first failed move and leaves the node cordoned. Fix the cause, then drain again or uncordon. |
| GPU apps | Only move to a node with a working nvidia runtime and enough free GPUs. An app no node can host stays put and is listed under `blocked` with a per-node reason. See [GPU scheduling](/ai-models#gpu-scheduling). |
| Databases | Move with the same checks as a single database move. One with read copies, an unfinished branch, or one being upgraded stays put and is listed as blocked. The old data stays on the drained node. |
| Linked apps and databases | Without mesh networking, an app and its databases go to the same server. If one of them cannot move, all of them stay. |
| Permission | The caller must be allowed to move every database on the node, also for a maintenance window that drains. Otherwise the request gets `403`. |
| Read copies and models | Cannot be moved, so any on the node is always listed as blocked. |
| Preview | `nodes drain <id> --dry-run` and `GET /api/v1/nodes/{id}/drain-plan` run the same checks and list everything that stays, with the reason. |

Progress is a job: poll `GET /api/v1/node-drains/{id}`, or use `nodes drain <id> --wait`. `nodes drains <id>` and `GET /api/v1/nodes/{id}/drains` list the newest 20.

A `NodeDrain` carries `status` (`running`, `succeeded`, `failed`), an `error`, the `blocked` list and the `moves` in the order they ran. The node page's **Drain** dialog polls it every couple of seconds and lists each move with its phase; the **Drains** card keeps the history.

### Deleting a node

`DELETE /api/v1/nodes/{id}` (CLI: `nodes delete <id>`)

- Refused with `409` while the node still has anything placed on it. Drain first.
- Also refused with `409` while the node holds a database copy or a model, `?force=true` included. Remove it first.
- Otherwise idempotent: deleting an already-deleted node ID succeeds.
- Closes the node's live agent session, so a deleted node's agent is disconnected.

## Wake a sleeping server {#wake-on-lan}

A home server that sleeps or is powered off can be woken from the dashboard or the CLI. The control plane sends a Wake on LAN packet, so it must sit on the same network as the server, and the server needs Wake on LAN turned on in its firmware.

```
levelrail-cli nodes wake NODE --set-mac aa:bb:cc:dd:ee:ff --broadcast 192.168.1.255
levelrail-cli nodes wake NODE
levelrail-cli nodes wake NODE --status
```

The broadcast address must be a private LAN address or 255.255.255.255. The dashboard shows a Wake button on an offline server, and the status shows when it came up after the packet. The UDP port is a runtime setting (default 9).

## Troubleshooting

<AccordionGroup>
<Accordion title="A node stays in 'pending' status and never becomes 'online'">

The node has enrolled but the control plane and agent have not successfully established a heartbeat yet.

Likely cause: the agent cannot reach the control plane at `APP_CONTROL_PLANE_ADDR`, or TLS verification is failing (for example the CA fingerprint does not match).

How to confirm: run `levelrail-cli nodes health <node-id>` to see the condition reason. Also check the agent logs on the node with `docker logs levelrail-agent` (if running as a container) or `journalctl -u levelrail-agent -n 50` (if running as a service).

Fix: check from the node that the host and port in `APP_CONTROL_PLANE_ADDR` answer (`nc -zv`). If the address is wrong, re-enroll with `levelrail-cli nodes reenroll-token <id>`. A CA fingerprint mismatch is explicit in the agent logs; mint a new token.

</Accordion>
<Accordion title="A node shows 'heartbeat stale' and is marked offline">

The control plane has not received a heartbeat from the node in the expected interval.

Likely cause: the agent has crashed, lost network connectivity, or the connection was idle long enough to be dropped by a firewall or NAT.

How to confirm: run `levelrail-cli nodes health <node-id>` to see how long ago the last heartbeat was received. Check if the agent process is running on the node (docker ps, systemctl status, or ps aux) and review its logs.

Fix: restart the agent. If it crashes repeatedly, check its logs for errors (permission denied, Docker socket not found). For chronic reconnection issues, increase the heartbeat timeout with `APP_NODE_HEARTBEAT_TIMEOUT` on the control plane (default 45 seconds) or improve the node's network stability.

</Accordion>
<Accordion title="Apps or databases cannot be placed on the new node">

The node is online and healthy but placement or moves are failing.

Likely cause: the node is cordoned (temporarily blocked from accepting new workloads), or does not have the workload type enabled (e.g., app placement is disabled when only builds are allowed).

How to confirm: run `levelrail-cli nodes get <node-id>` and check the `state` and `workload_config` fields. Also try `levelrail-cli apps get <app-name>` and check its placement constraints.

Fix: if the node is cordoned, uncordon it with `levelrail-cli nodes uncordon <node-id>`. If the workload type is disabled, enable it with `levelrail-cli nodes workloads <node-id> --accepts-app=true --accepts-build=true`. For placement constraints, check that any labels or selectors on the app match labels on the node.

</Accordion>
<Accordion title="The mesh is offline or nodes cannot reach each other">

The WireGuard mesh is not connecting nodes.

Likely cause: the mesh was not enabled during enrollment, WireGuard is not available on the node, or a firewall is blocking UDP 51820 (or the configured mesh port).

How to confirm: run `levelrail-cli nodes connectivity` to see mesh status for each node, or check `levelrail-cli nodes mesh` to view the mesh config. On the node, check if the WireGuard device exists with `ip link show wg0` (or the configured device name).

Fix: if the mesh was not enabled on enrollment, reenroll the node with mesh enabled or update the mesh config on the node. Allow UDP traffic on the mesh port (default 51820) is open between all nodes, including the control plane. If WireGuard is not installed, the agent logs will say so; install it with `sudo apt-get install wireguard` (Ubuntu/Debian) or `sudo dnf install wireguard-tools` (RHEL/Fedora) and restart the agent.

</Accordion>
<Accordion title="A node move or drain is stuck or failed">

Moving an app or database to another node is not completing.

Likely cause: the target node is unhealthy or not accepting workloads, the volumes are large, or a network partition interrupted the move.

How to confirm: `levelrail-cli nodes moves` lists moves and their status; `levelrail-cli nodes health <target-node-id>` shows the target's health.

Fix: if the target node is unhealthy, fix that first. If the move is hung, drain the node to a different target with `levelrail-cli nodes drain <source-node> --target <other-node>`. Large volumes take a long time; follow progress in the dashboard.

Still stuck? Run `levelrail-cli nodes list` and `levelrail-cli nodes health <node-id>` and attach their output to an issue on [GitHub](https://github.com/glincker/levelrail/issues).

</Accordion>
</AccordionGroup>

## More in this guide

<CardGroup cols={2}>
  <Card title="Placement and moves" href="/node-placement-and-moves">
    Decide where things run and move them safely.
  </Card>
  <Card title="Mesh and internal DNS" href="/node-mesh">
    Private networking between nodes.
  </Card>
  <Card title="Certificates and upkeep" href="/node-security-and-upkeep">
    Agent certificates, trust, metrics and patches.
  </Card>
  <Card title="API and CLI" href="/multi-node-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>

## Related pages

<CardGroup cols={2}>
<Card title="Node provisioning" href="/node-provisioning">
Create nodes at a cloud provider.
</Card>
<Card title="Build node routing" href="/build-node-routing">
Choose which node runs builds.
</Card>
<Card title="Network topology" href="/network-topology">
See every node with its apps, databases and connections.
</Card>
<Card title="Domains and ingress" href="/domains-and-ingress">
How the control plane's ingress routes to apps.
</Card>
<Card title="Backups and storage" href="/backups-and-storage">
Move app volumes to another node.
</Card>
<Card title="Observability" href="/observability">
Per-node metrics, resource usage and patch status.
</Card>
</CardGroup>

## Sections that moved {#sections-that-moved}

Older links to this page still work. Details now live here:

- <span id="agent-certificates-renewal-and-re-enrollment" /><span id="agent-version" /><span id="automatic-renewal" /><span id="capacity-guardrails-and-free-space" /><span id="fleet-wide-utilization" /><span id="how-agent-trust-works" /><span id="mint-a-re-enroll-token" /><span id="node-level-metrics" /><span id="os-patch-status" /><span id="re-enrolling-a-node" /><span id="revoking-a-certificate" /><span id="run-the-command-on-the-node" /><span id="security-note-what-is-and-is-not-verified" /><span id="seeing-expiry" /><span id="seeing-what-was-verified" /><span id="when-a-fingerprint-mismatch-appears" />[Certificates and upkeep](/node-security-and-upkeep)
- <span id="agent-self-update" /><span id="api-reference" /><span id="node-specific-change-history" /><span id="not-built-yet" /><span id="one-instance-per-matching-node" />[API and CLI](/multi-node-api)
- <span id="cross-node-database-connections" /><span id="enabling-the-mesh-on-the-control-plane" /><span id="give-every-agent-the-privileges" /><span id="match-the-brand" /><span id="multi-node-mesh-requirements" /><span id="open-the-hub" /><span id="pair-diagnostics" /><span id="rotating-a-nodes-mesh-key" /><span id="routing-to-apps-on-remote-nodes" /><span id="single-node-dns-caveat-containers-do-not-query-port-5390" /><span id="the-mesh-came-up-after-the-app-was-deployed" /><span id="viewing-mesh-status" /><span id="wireguard-mesh-and-internal-dns" />[Mesh and internal DNS](/node-mesh)
- <span id="dry-runs-where-would-it-land-and-what-if-a-zone-dies" /><span id="failure-domains-region-zone-and-provider" /><span id="labels-and-placement-selectors" /><span id="move-with-volumes" /><span id="moving-an-app-with-its-volumes" /><span id="phases" /><span id="resource-aware-placement-auto-placement" /><span id="rolling-zone-drain-canary-agent-updates-and-stranded-capacity" /><span id="simple-move" /><span id="special-cases" /><span id="steps" /><span id="taints-keep-workloads-off-a-node" /><span id="the-spread-scheduler" /><span id="tolerations-and-affinity-for-an-app" /><span id="tracking-progress" /><span id="tuning-and-guarantees" /><span id="verified-moves" /><span id="viewing-whats-placed-on-a-node" /><span id="when-a-node-stays-unreachable-beta" />[Placement and moves](/node-placement-and-moves)
