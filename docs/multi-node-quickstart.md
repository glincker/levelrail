---
title: "Multi-node quickstart"
icon: "/assets/icons/hard-drives.svg"
tag: "Beta"
sidebarTitle: "Add a second server"
description: The short path to a second server, what has been verified on real infrastructure, and what to check before relying on the WireGuard mesh across hosts.
"og:image": "https://docs.levelrail.com/public/og/multi-node-quickstart.png"
"twitter:image": "https://docs.levelrail.com/public/og/multi-node-quickstart.png"
"og:url": "https://docs.levelrail.com/multi-node-quickstart"
---

Outcome: a second server shows as `online` in `levelrail-cli nodes list` and can run apps.

<Note>
Before you start: a running control plane ([Getting started](/getting-started)), a second Linux server with systemd and outbound network access, and TCP 9443 open from that server to the control plane.
</Note>

This page is the short path to a second node. Each step links to the page that holds the detail, so nothing is repeated here. It also says plainly what has and has not been verified, per [Feature status](/feature-status).

<Steps>
<Step title="Get a second machine">

Pick one of two paths:

- Bring your own server: any Linux box with Docker, systemd and outbound network access works. Use [Enrolling over SSH](/multi-node#enrolling-over-ssh-instead-of-by-hand) to have the control plane set it up, or [enroll it by hand](/multi-node#enrolling-a-second-node).
- Create one at a cloud provider: Hetzner, DigitalOcean, AWS, Azure and GCP are supported. See the [multi-cloud provisioning quickstart](/multi-cloud-provisioning) for the command sequence and [Node provisioning](/node-provisioning) for credentials and cost.

</Step>
<Step title="Set the advertise host before enrolling">

Set `APP_AGENT_ADVERTISE_HOST` on the control plane to the host or IP the remote agent will dial (an IP address when the mesh is on). It defaults to `127.0.0.1`. With a mismatch, enrollment succeeds but the node's session then fails TLS hostname verification on every attempt, and the node stays `pending`. Details are in [multi-node](/multi-node#enrolling-a-second-node).

</Step>
<Step title="Enroll and confirm">

Mint a join token, run the agent with it, then check that the node reaches `online`:

```bash
levelrail-cli nodes join-token
levelrail-cli nodes list
```

A node left `pending` after its token was spent shows as "Never connected". Delete it and enroll again with a new token.

</Step>
<Step title="Place something on it">

Pick the node in an app's create form, run `levelrail-cli apps set-node <name> <node-id>`, or let [auto-placement](/node-placement-and-moves#resource-aware-placement-auto-placement) choose.

</Step>
</Steps>

## Three steps with the agent installer

`scripts/install-agent.sh` turns the manual enrollment into one command on the second server. It installs Docker if it is missing, downloads the agent for the host architecture, checks its SHA-256 (and the release signature when `cosign` is installed), writes `/etc/levelrail-agent/agent.env` with mode 0600, installs a systemd unit and starts it.

1. Install the control plane (see [install](/installing)) and set `APP_AGENT_ADVERTISE_HOST`.
2. Mint a token on the control plane: `levelrail-cli nodes add --name worker-1` (add `--mesh` for the WireGuard mesh). It prints the installer command with your token and CA fingerprint filled in.
3. Run that command on the second server:

```bash
curl -fsSL https://raw.githubusercontent.com/glincker/levelrail/main/scripts/install-agent.sh -o install-agent.sh
printf '%s' '<join token>' | sudo sh install-agent.sh --server <host>:9443 --ca-fingerprint <fingerprint> --token-stdin --name worker-1
```

The control plane does not serve the script itself, so the download is a separate step. The token goes through stdin so it never appears in the process list, and it is removed from the env file once the node has enrolled.

Options: `--mesh` (sets `APP_MESH_ENABLED=1` and adds `CAP_NET_ADMIN` and `/dev/net/tun` to the unit), `--version vX.Y.Z`, `--wait SECONDS` (default 60), `--token-file FILE`, and `--dry-run` to print every action without changing anything. Re-running it on an enrolled node upgrades the binary and needs no token. A token given on such a re-run is not used: the node keeps its identity unless you add `--reenroll`, which renames the old identity to `identity.json.old-<time>` and enrolls again.

Before installing anything, the script checks that `--server` accepts a TCP connection and stops with the port to open if it does not (on an upgrade it only warns). `--dry-run` lists the check without running it.

- Logs: `journalctl -u levelrail-agent -f`
- A second agent on the same host: pass `--unit-name NAME` (or set `LEVELRAIL_AGENT_UNIT_NAME`). The unit, `/etc/NAME` and `/var/lib/NAME` follow it; the default stays `levelrail-agent`.
- Uninstall: `sudo sh install-agent.sh --uninstall` removes the unit, binary and env file. It never touches Docker data or other software, and keeps the node identity so a reinstall rejoins as the same node.
- Firewall: allow TCP 9443 from the node to the control plane (agent mTLS), and UDP 51820 between nodes when the mesh is on. If ufw or firewalld is already active, [`install.sh`](/installing#second-server-ports) opens both on the control plane and `install-agent.sh --mesh` opens UDP 51820 on the node. `LEVELRAIL_OPEN_NODE_PORTS=0` skips this, and uninstall removes only the added rules. Cloud firewalls and security lists still need the same ports opened by hand.

The installer has run on a real arm64 server with a locally supplied binary (`LEVELRAIL_BINARY_FILE`). The release download and signature check have not been verified on a real host. The enrollment wait looks for the agent identity and an active service on the node; confirm the node shows `online` with `levelrail-cli nodes list` on the control plane.

## What has been verified

On 2026-12-21, pre-release 2.0 builds ran on two real servers at different providers: an x86_64 control plane and an arm64 worker.

- The worker joined over mTLS, and the WireGuard mesh was healthy in both directions.
- An image app on the worker answered over public HTTPS through the control plane.
- An app built from Git for the arm64 worker was refused without emulation on the control plane, and built, delivered and served once emulation was installed. Moving it to the x86_64 server was refused and it kept serving.
- Postgres (50,000 rows) and MySQL databases moved between the two CPU types in both directions with matching data.
- Stopping the agent marked the node offline, and the app returned after the agent restarted.
- Postgres and Redis databases on the worker were backed up and restored.

Still not covered:

- Downtime during a move was not measured.
- Draining a server, the failure policy in `notify` or `auto`, and more than two servers.
- Large images over a slow link, and a connection dropped during image transfer.
- Cloud provisioning against real accounts. See [what was not tested](/node-provisioning#what-was-not-tested).

For the mesh, open inbound UDP 51820 on the control plane and check `levelrail-cli nodes mesh` for a handshake per peer. See [mesh requirements](/node-mesh#multi-node-mesh-requirements).

## If the control plane dies

A container placed on a remote node keeps running, because the agent owns it through its own Docker connection. The agent takes no destructive action on disconnect and retries with exponential backoff until the control plane returns. That node's services are skipped for reconcile passes until then and report `Ready=False` with reason `NodeOffline`. When the mesh runs inside the agent, ingress cannot reach them either, so they stop serving through the control plane until the agent returns (about 35 seconds after an agent restart). [Resilience](/resilience) has the measured numbers, and [Resilience summary](/resilience-summary) has the overview.

A node that has just joined is not marked offline before its first heartbeat arrives, and a node whose heartbeats resume goes back to Online on its own.

## Troubleshooting

### Agent cannot connect to the control plane

The agent enrolled but cannot reach the control plane address and stays "pending".

Likely cause: APP_AGENT_ADVERTISE_HOST on the control plane is set to 127.0.0.1 (the default), which works only for single-node setups. Or, the agent was given the wrong address in APP_CONTROL_PLANE_ADDR.

How to confirm: on the control plane, run `grep APP_AGENT_ADVERTISE_HOST /etc/systemd/system/levelrail.service.d/*`. If it is missing or 127.0.0.1, or if the agent was given a different host, enrollment will fail TLS verification. Check the agent logs with `docker logs levelrail-agent | grep -i tls` or `journalctl -u levelrail-agent | grep -i tls`.

Fix: on the control plane, set APP_AGENT_ADVERTISE_HOST to the control plane's actual hostname or IP (the one the agent can reach, not an internal 127.0.0.1). Edit the systemd unit with `sudo systemctl edit levelrail` and add `Environment=APP_AGENT_ADVERTISE_HOST=<host>`, then restart. Re-enroll the agent with a new token.

### "Never connected" appears after the token is spent

The enrollment succeeded (the token was used) but the node never connected.

Likely cause: the agent crashed or could not reach the control plane. See "Agent cannot connect to the control plane" above.

How to confirm: check the agent logs on the node (docker logs or journalctl) for error messages.

Fix: delete the node from the Nodes page or with `levelrail-cli nodes delete <node-id>`, mint a new join token, and try again with the diagnostics above.

### Workloads on the new node stop after the control plane restarts

Apps or databases placed on a new node are not recovering their desired state after the control plane comes back online.

Likely cause: this is expected during the connection re-establishment window. The agent keeps the workload running, but the control plane needs to reconnect and resume reconciliation.

How to confirm: wait a few seconds and check `levelrail-cli nodes health <node-id>`. Once heartbeat is Recent, the control plane resumes management.

Fix: no action needed. If the node is offline for more than a few minutes, the node status will show Offline, but containers keep running. Once the node reconnects, the control plane resumes managing them.

Still stuck? Check the [Multi-node](/multi-node) troubleshooting section or run `levelrail-cli nodes health <node-id>` and attach its output to an issue on [GitHub](https://github.com/glincker/levelrail/issues).

## Next steps

<CardGroup cols={2}>
<Card title="Multi-node" href="/multi-node">

Enrollment, placement, health, certificates, mesh and the [CLI reference](/cli-reference).

</Card>
<Card title="Node provisioning" href="/node-provisioning">

Provider credentials, cost and known gaps.

</Card>
<Card title="Build node routing" href="/build-node-routing">

Keep builds off nodes that serve traffic.

</Card>
<Card title="Network topology" href="/network-topology">

See nodes, apps and databases on the mesh.

</Card>
</CardGroup>
