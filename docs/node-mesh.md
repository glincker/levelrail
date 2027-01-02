---
title: "WireGuard mesh and internal DNS"
sidebarTitle: "Mesh and internal DNS"
description: "Turn on the encrypted mesh between nodes, check its status, rotate keys, connect apps to databases on other nodes and route to remote apps."
"og:url": "https://docs.levelrail.com/node-mesh"
---

The mesh gives nodes an encrypted private network and internal names. Start with [Enabling the mesh](#enabling-the-mesh-on-the-control-plane).

## WireGuard mesh and internal DNS

An app's database connection string is baked into the container environment at creation time, so it does not rewrite itself when a database moves. The fix is DNS names from the start. `internal/reconcile/mesh` keeps the mapping current: every pass it reads node and placement data, distributes WireGuard configuration, and rebuilds the internal DNS zone (`<brand-short-name>.internal`, for example `levelrail.internal`).

When mesh is enabled, database env vars (like `DATABASE_URL`, or any `{ from: postgres.main.url }` reference in `app.yaml`) automatically resolve to the database's mesh DNS name, so an app on one node can connect to a database on another with no app-side changes. Without mesh, they resolve to the database container's Docker name, reachable only within that node's Docker network.

### Enabling the mesh on the control plane

Turn it on from **Network > Mesh networking** in the dashboard, or with the CLI (default: off):

```bash
levelrail-cli network mesh status     # state plus the readiness checks
levelrail-cli network mesh enable     # root only; refused while a check fails
levelrail-cli network mesh disable    # --force when other nodes are enrolled
```

The readiness list checks WireGuard support (kernel module, or wireguard-go with root and `/dev/net/tun`), that the UDP port is free, whether `ufw` is blocking it, and whether a public address is set for agents to dial. A failing check blocks enabling and shows a fix hint. The choice is saved and applies on the next control plane restart. Setting `APP_MESH_ENABLED` on the server pins the mesh on or off and wins over the saved choice (the card then shows it as read-only). A mesh setup failure is logged and the control plane still starts.

Enabling brings up the control plane's own WireGuard device, interface and mesh address, its own DNS server, and a self-peer entry for the local node.

The WireGuard device and interface are created when the first other node joins, so a single server does not pay for them. If the mesh DNS server listens on port 53, they are created at startup.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_MESH_ENABLED` | off | Set to `1` to enable the mesh. |
| `APP_MESH_CIDR` | `10.0.0.0/8` (picked automatically) | WireGuard mesh subnet. An invalid override is logged as a warning and the default is used. |
| `APP_MESH_DNS_ADDR` | `:5390` | Bind address of the internal DNS server. |

<Accordion title="Single-node DNS caveat: containers do not query port 5390">

Docker container DNS accepts only a bare IP address, never a custom port. With the default `:5390`, no container actually queries the mesh DNS server and containers fall back to Docker's embedded resolver. To make containers use it:

1. Set `APP_MESH_DNS_ADDR=:53`.
2. Grant the process permission to bind port 53 (for example via `setcap` on Linux).
3. Restart the control plane.

Mesh failures (disabled, DNS not on 53, and so on) log warnings but never break anything.

</Accordion>

### Multi-node mesh requirements

The control plane sends `ApplyMesh` and `RotateMeshKey` requests to each enrolled agent, and the agent applies them to its own WireGuard device when started with `APP_MESH_ENABLED=1`. This has run between two real servers at different providers (2026-12-21), not with three or more or behind strict NAT, so treat cross-host mesh as lightly proven.

<Steps>
<Step title="Give every agent the privileges">

Run as root with `--cap-add NET_ADMIN --device /dev/net/tun -e APP_MESH_ENABLED=1` (the image already runs as root). Nothing else is needed: no extra sysctls and no `ip` binary. Without these the agent keeps serving containers and logs `mesh networking disabled on this node`. Nodes enrolled through the dashboard's SSH or cloud provisioning flows get all of this automatically when the control plane itself runs with `APP_MESH_ENABLED=1`.

</Step>
<Step title="Open the hub">

The control plane is the hub: agents send WireGuard handshakes to `APP_AGENT_ADVERTISE_HOST` on UDP `51820`. Set that variable to the control plane's public IP address (a hostname enrols but the endpoint cannot be parsed, and handshakes never happen), and allow **inbound UDP 51820** on its firewall and cloud security group. A loopback advertise host leaves agents with no endpoint (`no known endpoint for peer`); `levelrail-cli doctor` reports this as `mesh_hub_endpoint`.

</Step>
<Step title="Match the brand">

The interface name comes from the brand short name. The agent image carries the default `brand.yaml`; override with `APP_BRAND_SHORT_NAME` (or mount your own at `APP_BRAND_FILE`) if you rebrand the control plane.

</Step>
</Steps>

The agent saves its last peer list and mesh address (never the private key) next to its identity file, and applies them when it restarts, even while the control plane is down. Starting the agent with the mesh off deletes that file. This restore has unit tests only, with no run on a real host yet.

Worker to worker WireGuard endpoints are recorded from where each agent connects, on UDP `51820`, so workers reach each other directly without extra configuration.

### Viewing mesh status

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli nodes mesh
```

</Tab>
<Tab title="API">

```bash
curl -H "Authorization: Bearer $TOKEN" \
  https://control-plane.example.com/api/v1/mesh
```

</Tab>
</Tabs>

| Field | Meaning |
| --- | --- |
| Backend | `kernel` (WireGuard kernel module), `userspace` (wireguard-go fallback), or `disabled`. |
| Interface | The WireGuard device name, derived from the brand short name (for example `levelrail0`), on the control plane and every agent. |
| Mesh address | The local node's assigned IP in the mesh. |
| Public key | The local node's WireGuard public key. |
| Last rotation | Timestamp and state if a key rotation is in progress (confirming or confirmed). |
| Peers | One per enrolled node: mesh address, last handshake, health status, and whether it has a live device entry. |

A peer with `live: false` is registered in the node inventory but the mesh device has no live entry yet (the reconciler has not reached it this pass, or peering has not converged).

### Pair diagnostics

```bash
levelrail-cli nodes connectivity
```

`GET /api/v1/mesh/connectivity` returns every node's WireGuard view of every other node as pairs, each `ok`, `degraded`, `down` or `unknown`, with a per-direction link state (`healthy`, `stale`, `never`, `no_peer`, `unknown`), last handshake, endpoint and a `hint` for a bad pair. It returns `501` when the mesh is off. The Network page shows the same matrix under **Node connectivity**.

### Rotating a node's mesh key

Generates a fresh WireGuard keypair for a node and makes it that node's live mesh identity immediately. Works for any node with a live session, local or remote.

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli nodes rotate-key <node-id>
```

</Tab>
<Tab title="API">

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" \
  https://control-plane.example.com/api/v1/nodes/<node-id>/mesh/rotate-key
```

</Tab>
</Tabs>

- The new public key is recorded and the mesh reconciler propagates it to every peer on its next pass.
- Watch the `rotation` field in `levelrail-cli nodes mesh` to see when every reachable peer has caught up. A brief reconnect blip on mesh traffic is possible until then.
- A remote node with no live agent session fails the rotation. Both routes return `501` when mesh networking is not enabled.

If a peer looks stuck, `levelrail-cli nodes rejoin-mesh <node-id>` (`POST /api/v1/nodes/{id}/mesh/rejoin`) forces an immediate mesh reconcile. It is a fleet-wide resync, not a per-node operation.

### Cross-node database connections

With the mesh on, an app on one node can use a database on another.

- The app's `DATABASE_URL` uses `<db>.<zone>:<mesh port>`.
- The name is pinned in the container's `/etc/hosts` to the database node's mesh address, so no DNS server has to be reachable from the container.
- Mesh ports are allocated from `APP_MESH_DB_PORT_MIN` to `APP_MESH_DB_PORT_MAX` (default `21000` to `21999`).
- A database is published on its node's mesh address only once an app on another node uses it, and never on a wildcard or public address.
- Without the mesh, a move that would split an app from its database is refused, except inside a drain.

### Routing to apps on remote nodes

<Note>
The embedded Caddy ingress ([Domains and ingress](/domains-and-ingress)) runs in the control plane's own process. A worker node has **no public listener**: nothing is bound to 80/443 there. Ingress reaches an app on a worker through that node's mesh address, so its domains and its `<app>.<ip>.sslip.io` hostname work with normal TLS.
</Note>

How a remote app is reached:

1. The app controller publishes the container's main port on the worker's **mesh address** (for example `10.181.0.2:32768`), never on `0.0.0.0` and never on a public interface.
2. The ingress controller dials `<mesh-ip>:<host-port>` and obtains the TLS certificate for the hostname as usual (ACME for custom domains and sslip.io names, or your uploaded certificate).
3. The path counts as healthy when the node has a mesh address and the control plane's WireGuard device has a handshake with it from the last 3 minutes.

How this interacts with `bind_address` and `host_port`:

| App setting on a remote node | Published on the worker as |
| --- | --- |
| `private` (default) | the node's mesh IP while the path is healthy, else `127.0.0.1` |
| `public` | `0.0.0.0` (your explicit choice, also reachable over the mesh) |
| a literal IP | that IP, unchanged (ingress routes only if it is the mesh IP or a wildcard) |
| `host_port` pinned | the pinned port on the same address as above |

Only the app's main port moves. App streams, [managed databases](/managing-databases) and every unpublished container port are untouched: a database is never bound to the mesh address by this feature.

<Warning>
If the mesh path is down (mesh off, node not joined, no recent handshake), the app is **not** routed: a browser gets a TLS handshake failure while the app reports healthy. Levelrail reports this as the `NoMeshIngressPath` reason on the app's `CrossNodeIngress` condition, in `levelrail-cli doctor` (`cross_node_ingress`), in preflight and on the Traffic page, each with the cause and a fix.
</Warning>

```bash
levelrail-cli nodes mesh                                              # see which peer has no handshake
levelrail-cli apps set-node <name> <the control plane's own node id>  # or move it back
```

The condition clears on the next reconcile pass after the mesh is healthy. Typical causes:

| Reason shown | Fix |
| --- | --- |
| `mesh networking is off` | Enable it on the Network page (or `levelrail-cli network mesh enable`) and restart the control plane. |
| `the node has not joined the mesh yet` | Check `levelrail-cli nodes mesh`. |
| `no recent WireGuard handshake` | Open UDP 51820 between the hosts. |
| `publishes its port on loopback only` | Transient: the app controller republishes it on its next pass. |

<Accordion title="The mesh came up after the app was deployed">

The reconciler is level-triggered: when it sees a running container whose main port is still on loopback and the path is now healthy, it removes that container and recreates it with the mesh bind (a brief restart; the app was unreachable through ingress anyway). A mesh flap never recreates a container: once bound, it stays bound while the path is down, and the condition reports the outage.

This does not move databases or app streams onto the mesh, and auto-placement still prefers the control plane's own node for apps created with a domain.

</Accordion>

## Next steps

<CardGroup cols={2}>
  <Card title="Multi-node" href="/multi-node">
    Add a node and check its health.
  </Card>
  <Card title="Placement and moves" href="/node-placement-and-moves">
    Decide where things run and move them safely.
  </Card>
  <Card title="Certificates and upkeep" href="/node-security-and-upkeep">
    Agent certificates, trust, metrics and patches.
  </Card>
  <Card title="API and CLI" href="/multi-node-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
