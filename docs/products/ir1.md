---
title: "Levelrail IR1 Images"
sidebarTitle: "IR1 Images"
description: "Levelrail IR1 Images is the image registry, offline bundles and updates. Every image you need, even offline."
"og:url": "https://docs.levelrail.com/products/ir1"
product: ir1
code: IR1
slug: ir1
motto: "Every image you need, even offline."
---

Levelrail IR1 Images is the image registry, offline bundles and updates. Use it to manage the container images your apps run and to update Levelrail itself.

**Why IR1:** I for Image, R for Registry, and no letter repeats, so the code ends in 1.

## What it does

- List and clean up images on a node.
- Private registry credentials.
- Automatic image updates for apps.
- Supply chain checks and release verification.
- Offline install and the update center.

## Try it

```bash
levelrail-cli images list
levelrail-cli update --check
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail AC1 Catalog](/products/ac1): the one-click app catalog and templates
- [Levelrail BR2 Backups](/products/br2): backup, restore and restore drills for apps, volumes and databases

## Guides

- [Images](/images)
- [Private registries](/private-registries)
- [Image auto-update](/image-auto-update)
- [Supply chain visibility](/supply-chain)
- [Verify a release](/verify-a-release)
- [Offline install](/offline-install)
- [Update center](/update-center)
