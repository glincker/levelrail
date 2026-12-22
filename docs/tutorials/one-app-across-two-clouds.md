---
title: "Run one app across two clouds"
sidebarTitle: "One app, two clouds"
description: Join a server at a second cloud, keep the database on one server, run a copy of the app on each, and know exactly what happens when a server's agent stops.
"og:url": "https://docs.levelrail.com/tutorials/one-app-across-two-clouds"
---

You end with one app running as two copies, one on an x86_64 server at one cloud and one on an arm64 server at another, with a Postgres database on the second. The ingress stays on the control plane.

<Warning>
While a server's agent is stopped, the app on that server is unreachable through the mesh, even though its container keeps running. The mesh runs inside the agent. A copy on another server keeps answering, but the database is still a single copy, and the control plane is still a single ingress.
</Warning>

## What was measured

On 2026-12-22, a pre-release 2.0 build ran on two real servers at two cloud providers: an x86_64 control plane and an arm64 worker, with one request per second.

| What happened on the worker | Result |
| --- | --- |
| Agent restarted (app on the worker only) | no failed requests |
| Agent killed, then restarted automatically | two gaps of 4 seconds |
| Agent stopped for 5 minutes (app on the worker only) | unreachable for 307 seconds |
| Agent stopped for 150 seconds, a second copy on the other server | 1 failed request of 151, then two requests of 2.4 seconds about every 33 seconds |

## Before you start

- A control plane with Docker and a public IP address, and a second Linux server at another provider.
- TCP 9443 open from the second server to the control plane, and UDP 51820 open between them, in the cloud firewall too.
- An app image that lists both `linux/amd64` and `linux/arm64`. It must be stateless: an app with volumes or host mounts is never spread.

## CPU types

- An image that Levelrail built from your code runs on one CPU type, so it cannot run a copy on each of these two servers. Use a multi-platform image from a registry.
- Levelrail looks up public registry images and skips a server with no build. It cannot check private images in advance, so confirm both platforms yourself. Each image is checked again when it starts.
- Database files are never copied between CPU types. A Postgres move from arm64 to x86_64 dumps and restores instead.

<Steps>
<Step title="Join the second server with the mesh">

Set `APP_AGENT_ADVERTISE_HOST` on the control plane to its public IP address (not a hostname). Then turn the mesh on and restart the control plane:

```bash
levelrail-cli network mesh enable
levelrail-cli nodes add --name cloud-b --mesh
```

Run the command that `nodes add` prints on the second server, as in [the multi-node quickstart](/multi-node-quickstart). Then check that the node is online and each peer has a handshake:

```bash
levelrail-cli nodes list
levelrail-cli nodes mesh
```

</Step>
<Step title="Create the database on one server">

```bash
levelrail-cli databases create --name main --engine postgres --node-id <cloud-b node id>
```

</Step>
<Step title="Turn on replica spread">

Spread is off by default. Without it, every copy runs on the same server.

```bash
levelrail-cli settings runtime set placement.replica_spread true
```

</Step>
<Step title="Create the app with an open bind address">

The default bind address is `private` (loopback). A copy on another server cannot be reached on loopback, so spread is refused and `apps get` only says all copies are on the same server. Set the bind address when you create the app:

```bash
levelrail-cli apps create --name web --image <your image> --port <port> \
  --replicas 2 --bind-address public --attach-database main
```

<Warning>
`public` publishes the app's port on every interface of each server that runs a copy. Anyone who can reach that port skips the ingress, including TLS and its access rules. Block the port from the internet in each cloud firewall, and leave it open on the mesh.
</Warning>

`--attach-database` sets `DATABASE_URL`. With the mesh on, it uses the database's [mesh name](/node-mesh#cross-node-database-connections), so the copy on the other server connects across the mesh. On the two servers above this worked in both directions: an app on the x86_64 server wrote 100,000 rows over TLS to Postgres on the arm64 server, and an app on the arm64 server queried Postgres on the x86_64 server. Still check your own app with a request that reads the database.

</Step>
<Step title="Check the spread">

```bash
levelrail-cli apps get web
```

Look for `replicas: 2, spread over 2 servers`. If it says all on the same server, check the setting, the bind address, the app's volumes, and that both servers are online and can run the image.

Then add your domain ([Domains and ingress](/domains-and-ingress)).

</Step>
<Step title="Back up the database off the server">

Schedule a backup to S3 storage that is not on the database's server, then restore it once as a new database. See [back up Postgres to S3](/tutorials/back-up-postgres-to-s3). A target on the same server is refused.

</Step>
</Steps>

## Move the database to the other server

Preview first, then move. The database is down while it dumps and restores, and apps that depend on it are restarted.

```bash
levelrail-cli nodes move database main --to <node id> --dry-run
levelrail-cli nodes move database main --to <node id> --wait
```

In the real run, a 2,000,000 row Postgres moved from the arm64 server to the x86_64 server in 66 seconds with matching data. Cancelling an earlier attempt during the copy rolled it back with the source intact. A dump and restore reports no byte progress. The old data stays on the server the database left, see [the old copy stays on the source](/node-placement-and-moves#the-old-copy-stays-on-the-source).

## Limits

- A stopped agent cuts that server off from the mesh, including the database if it runs there. Then neither app copy can use it.
- The control plane is the only ingress. If it is down, the app is not reachable through your domain.
- Two servers is what was tested. Three or more, and servers behind strict NAT, were not.
- Stateful apps are not spread. Keep their data on one server and back it up.

## Next steps

- [Survive a node loss](/tutorials/survive-a-node-loss)
- [Placement and moves](/node-placement-and-moves)
- [Mesh and internal DNS](/node-mesh)
