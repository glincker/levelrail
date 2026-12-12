---
title: "Encryption view in the Security center"
description: "See path by path what is encrypted right now: dashboard access, app certificates, agent links and node traffic, from the dashboard, the CLI or the API."
---

The Security center has an **Encryption** tab that shows, path by path, what is encrypted right now. It needs root access. Agent tokens and demo visitors cannot read it.

The same data is available from the CLI and the API:

```
levelrail-cli security encryption
levelrail-cli security encryption --json
GET /api/v1/security/encryption
```

## The three states

| State | Meaning |
| --- | --- |
| Encrypted | Live state shows the protection in use |
| Not encrypted | No protection applies to this path |
| Unknown | A protection may be configured, but nothing this view reads proves it |

Unknown is not a failure and not a pass. Check the path with a client or a host tool if you need an answer.

## The paths

| Path | What is read | Limits |
| --- | --- | --- |
| Dashboard and API access | The connection your own request arrived on | Says nothing about other listeners or other clients |
| App ingress certificates | Stored certificates and their expiry, and recorded checks through your own proxy | Served certificates are not probed. A stored certificate alone stays unknown |
| Control plane to agents | Node status and the recorded agent certificate | An offline node is unknown |
| Node to node app traffic | The mesh switch and recent WireGuard handshakes seen by the control plane host | Pairs of two remote nodes are not listed. Only traffic sent to mesh addresses is covered |
| Same host app traffic | Always not encrypted | Docker bridge networks isolate apps, they do not encrypt |
| Database connections | TLS settings per managed and external database | Connections are not probed, so a configured database stays unknown |
| Backup targets | Endpoint scheme, recorded successful backups or target checks, and the format of recent database dumps | Volume archives and storage side encryption are not covered |
| Secrets at rest | The secrets store, and whether the master key file is wrapped | A key supplied through the environment is unknown |

## Reading a row

Each row has a state, a reason and, where a real setting exists, a note on how to turn protection on. Certificate rows also show the expiry date. Each section lists at most 200 rows and says how many more there are.

The view never returns keys, certificates or file paths.

See also [Security](./security.md), [Multi-node](./multi-node.md) and [Managing databases](./managing-databases.md).
