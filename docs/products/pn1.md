---
title: "Levelrail PN1 Networks"
sidebarTitle: "PN1 Networks"
description: "Levelrail PN1 Networks is private networks between your servers and apps. Servers talk privately. Nobody else listens."
"og:url": "https://docs.levelrail.com/products/pn1"
product: pn1
code: PN1
slug: pn1
motto: "Servers talk privately. Nobody else listens."
---

Levelrail PN1 Networks is private networks between your servers and apps. Use it to let your servers and apps reach each other without going over the public internet. Private networks are beta today.

**Why PN1:** P for Private, N for Network, and no letter repeats, so the code ends in 1.

## What it does

- Private networks with allow rules.
- A node mesh and mesh DNS.
- A network topology view.
- Firewall and host firewall controls.

## Try it

```bash
levelrail-cli network mesh status
levelrail-cli firewall status
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail NC2 Nodes](/products/nc2): the node control center for every server in your fleet
- [Levelrail PT1 Tunnels](/products/pt1): private tunnels that publish apps without opening a port
- [Levelrail DG1 Domains](/products/dg1): the domain gateway: domains, DNS, certificates and ingress

## Guides

- [Private networks and allow rules](/private-networks)
- [WireGuard mesh and internal DNS](/node-mesh)
- [Mesh DNS on the bridge gateways (beta)](/mesh-dns)
- [Network topology view](/network-topology)
- [Firewall](/firewall)
- [Host firewall](/host-firewall)
