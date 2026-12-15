---
title: "Levelrail NC2 Nodes"
sidebarTitle: "NC2 Nodes"
description: "Levelrail NC2 Nodes is the node control center for every server in your fleet. Every server, one control room."
"og:url": "https://docs.levelrail.com/products/nc2"
product: nc2
code: NC2
slug: nc2
motto: "Every server, one control room."
---

Levelrail NC2 Nodes is the node control center for every server in your fleet. Use it when one server is not enough, or you want to see all of them in one place.

**Why NC2:** One N for Node and two C's for Control Center, counted the way EC2 counts its C's.

## What it does

- Add a node over SSH or from a cloud provider. Multi-node is beta today.
- Provisioning, security checks and upkeep for each node.
- Host pressure signals and automatic cleanup (the janitor).
- Server patching.

## Try it

```bash
levelrail-cli nodes add --name edge-1 --preflight
levelrail-cli janitor status
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail P2 Placement](/products/p2): the placement planner that decides which node runs each app
- [Levelrail PN1 Networks](/products/pn1): private networks between your servers and apps
- [Levelrail BR2 Backups](/products/br2): backup, restore and restore drills for apps, volumes and databases

## Guides

- [Multi-node: adding and managing nodes](/multi-node)
- [Multi-node quickstart](/multi-node-quickstart)
- [Add a node anywhere](/add-node-anywhere)
- [Add a server over SSH](/add-node-over-ssh)
- [Node provisioning](/node-provisioning)
- [Agent trust, certificates and node upkeep](/node-security-and-upkeep)
- [Host pressure guard (beta)](/host-pressure)
- [Automatic cleanup](/janitor)
- [Server patching](/server-patching)
