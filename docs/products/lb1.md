---
title: "Levelrail LB1 Balancer"
sidebarTitle: "LB1 Balancer"
description: "Levelrail LB1 Balancer is the HTTP load balancer (experimental). Traffic only rides the healthy tracks."
"og:url": "https://docs.levelrail.com/products/lb1"
product: lb1
code: LB1
slug: lb1
motto: "Traffic only rides the healthy tracks."
---

Levelrail LB1 Balancer is the HTTP load balancer (experimental). Use it to spread HTTP traffic across replicas. It is experimental and off by default; see [Experimental features](/experimental-features).

**Why LB1:** LB is the standard short form of load balancer, and no letter repeats, so the code ends in 1.

## What it does

- Balance HTTP traffic across the replicas of an app.
- Send traffic only to healthy replicas.
- Split testing on static sites.

## Try it

```bash
levelrail-cli lb list
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail DG1 Domains](/products/dg1): the domain gateway: domains, DNS, certificates and ingress
- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail P2 Placement](/products/p2): the placement planner that decides which node runs each app

## Guides

- [Load balancing across replicas](/load-balancing)
- [Split testing](/split-testing)
