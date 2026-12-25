---
title: "Network topology view"
description: Read the Network page, how this server and nodes group into cards, how to turn the mesh on, and what the connection and reachability notes mean.
"og:url": "https://docs.levelrail.com/network-topology"
---

The **Network** page shows every node, app, database, and load-balanced service on the mesh at once, grouped by node, with a note under each app for the database it connects to. It is read-only and built from data the dashboard already has, so it needs no configuration. Find it under **Infrastructure > Network**.

![Levelrail network topology view showing a node zone with its apps, mesh addresses, and a load-balanced service](assets/screenshots/network-topology.png)

```mermaid
graph TB
  CP["Control plane<br/>GET /api/v1/network/topology"]
  subgraph Z1["Zone: node eu-1 (online)"]
    A1["App: web"]
    A2["App: worker"]
  end
  subgraph Z2["Zone: node us-1 (online, cordoned)"]
    D1["Database: main"]
  end
  subgraph ZU["Unplaced"]
    R1["Resources on a node<br/>the control plane no longer knows about"]
  end
  CP --> Z1
  CP --> Z2
  CP --> ZU
  A1 -.->|app to database connection| D1
  A2 -.->|"no mesh address (unreachable)"| D1
```

## Zones

The first card is always **This server (control plane)**, with its hostname and address. Apps and databases with an empty placement, or placed on the control plane's own node, are listed there, so a single server shows one card and no warnings. Every other enrolled node is its own card, labeled with the node's optional **Region** field (set on the node's detail page; free text) or its name.

Resources placed on a node ID the control plane does not know (for example, a deleted node) land in an **Unplaced** card that names the stale node IDs, instead of being dropped. Move them to this server from the app or database, or re-add the node.

A node card's header also shows the node's status (`online`, `offline`, `pending`) and a separate **Cordoned** badge when the node isn't schedulable, plus its mesh address or "Not on the mesh yet" when it has none.

Each resource row shows its internal DNS name (with a copy button) and, for an app, its port. With the mesh off the row carries a neutral **local** tag. The summary row above the cards shows servers, mesh state, the internal zone, and the resource count.

## Mesh networking card

The **Mesh networking** card shows whether the mesh is off, on, waiting for a restart, or failed to start, with a readiness checklist and an **Enable mesh** button (administrators only). See [Multi-node](/node-mesh#enabling-the-mesh-on-the-control-plane) for what each check means and the CLI (`levelrail-cli network mesh status|enable|disable`). The API is `GET` and `PUT /api/v1/mesh/settings`.

The same card sets the address agents connect to (`levelrail-cli network mesh set-address <host>`, or `agent_host` on the API). It applies without a restart: the agent certificate is reissued and keeps every address it covered before, so agents that still dial an old address stay connected, also after a restart. Use `default` on the CLI to go back to `APP_AGENT_ADVERTISE_HOST`.

The Network page also has a **Restart control plane** button (administrators only), used when the mesh is waiting for a restart. The CLI equivalent is `levelrail-cli system restart --wait`, see [CLI reference](/cli-reference#system-restart).

## Changing the control plane address

Each server dials the address in its own agent settings, so a new address does not move the servers by itself. After you save it, the card (administrators only) and `levelrail-cli network mesh addresses` list every server that is not on the current address yet, with one command to run on that server. The command changes `APP_CONTROL_PLANE_ADDR` in the settings file the agent service uses (`/etc/levelrail-agent.env` or `/etc/levelrail-agent/agent.env`) and restarts the agent. It first checks that the new address answers with the certificate of this control plane. Without `openssl` it can only check the port, and says so. It keeps a copy next to the file (`.bak`), prints the way back, and puts the old file back when the agent does not start.

The command is for Linux servers where the agent runs as a systemd service. On Windows, macOS, Kubernetes or your own `docker run`, set `APP_CONTROL_PLANE_ADDR` to the new `host:port` where the agent is configured, then restart the agent.

An old address keeps working only while it still leads to the control plane. When the server behind an IP is gone, agents that dial that IP cannot connect until they are moved.

| Shown | Meaning |
| --- | --- |
| Current address, old address | The server is connected and this is the address it dialed. |
| An IP address, not known which | The connection does not prove which IP was dialed, for example behind Docker or a cloud NAT. |
| Unknown name | The server dialed a name that is not remembered. Its next connection fails until you add the name or move the server. |
| Waiting | The control plane restarted and the server has not connected again yet. |
| Not connected | The server is offline, so its address is not known. |

When nobody uses an old address, choose **Forget**, or run `levelrail-cli network mesh addresses forget <host>`. This is refused while a server uses the address or cannot be checked. **Forget anyway** (`--force`) names those servers first. The current address can never be forgotten. Up to 16 old addresses are remembered. Running [migration agents](/migration-agent) are not listed, start one again with a new command if it used the old address.

If a server was cut off by a change made before this list existed, add the address it still dials with **Add an old address** or `levelrail-cli network mesh addresses add <host>`. The server connects again on its own.

The API is `GET` and `POST /api/v1/mesh/agent-addresses` and `DELETE /api/v1/mesh/agent-addresses/{address}`.

## Reading the connections

An app row shows **Connects to `<database>`** whenever the app has a connection to it, from either the [connections feature](/connecting-apps-to-databases) or the older single-attachment flow. Both are combined here, so this view reflects every app-to-database link regardless of which mechanism created it.

When the mesh is on, an app or database with no mesh address shows a "No mesh address" warning: it exists in the desired state but the mesh reconciler hasn't given it an address yet, so any cross-node connection to or from it will not resolve until that changes. A remote app also needs a healthy mesh path before the control plane's ingress can serve its domains: see [Routing to apps on remote nodes](/node-mesh#routing-to-apps-on-remote-nodes).

## Legend

- **Node / zone**: a managed node, grouped by region.
- **App** / **Database**: a deployed app or [managed database](/managing-databases), placed under the node it runs on.
- **Load balanced**: a service the reconciler is load-balancing across its own replicas (this platform balances a service's own replicas, not multiple distinct backends).
- **Connects to**: a note under an app for each database it connects to.
- **No mesh address**: the mesh is on but the resource has no mesh address yet. Never shown while the mesh is off.
- **local**: the resource is on this server and reachable directly.

## From the CLI and API

`levelrail-cli nodes topology` prints the same summary as a table, and `--json` prints the raw response. The API is `GET /api/v1/network/topology` (`read` ability), documented in the [API reference](/api-reference).

## Troubleshooting

### Apps show "No mesh address" even though the mesh is enabled

The mesh is on but the app hasn't been assigned an internal DNS name yet.

Likely cause: the mesh reconciler hasn't run since the app was deployed, or the WireGuard device is not healthy on some nodes.

How to confirm: open the Infrastructure > Network page and look for the "No mesh address" warning. Also run `levelrail-cli network mesh status` to check if the mesh is healthy.

Fix: wait a minute for the reconciler to run. If the warning persists, check mesh status with `levelrail-cli network mesh status` and look for any failure reasons. If the mesh shows failures, restart the control plane with `levelrail-cli system restart --wait` and give the mesh a moment to establish peer connections.

### Apps on different nodes cannot reach each other

An app on one node cannot connect to an app or database on another node by internal DNS name.

Likely cause: the mesh is off, or there is a network partition between the nodes.

How to confirm: open Infrastructure > Network and check if the mesh is on (the Mesh networking card should show "On"). Also run `levelrail-cli nodes connectivity` to see which node pairs can reach each other.

Fix: if the mesh is off, enable it with Infrastructure > Network > **Enable mesh** or `levelrail-cli network mesh enable`. If connectivity is broken between specific nodes, check that UDP 51820 is open between them (or the configured mesh port), and that all nodes have the WireGuard device (`ip link show wg0` on the node). If WireGuard is missing, install it and restart the agent.

