---
title: "Levelrail OB1 Buckets"
sidebarTitle: "OB1 Buckets"
description: "Levelrail OB1 Buckets is S3 compatible object storage and volumes. S3 storage on disks you own."
"og:url": "https://docs.levelrail.com/products/ob1"
product: ob1
code: OB1
slug: ob1
motto: "S3 storage on disks you own."
---

Levelrail OB1 Buckets is S3 compatible object storage and volumes. Use it for files your apps store, on disks you own.

**Why OB1:** O for Object, B for Buckets, and no letter repeats, so the code ends in 1.

## What it does

- Built in S3 compatible object storage.
- Asset buckets that point at a storage destination.
- Volume files you can browse.
- Log archive and network shares.

## Try it

```bash
levelrail-cli storage builtin enable
levelrail-cli assets buckets create media --target <storage-destination-id>
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail BR2 Backups](/products/br2): backup, restore and restore drills for apps, volumes and databases
- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail NC2 Nodes](/products/nc2): the node control center for every server in your fleet

## Guides

- [Object storage](/object-storage)
- [Built-in object storage](/builtin-object-storage)
- [Assets](/asset-buckets)
- [Volume files](/volume-files)
- [Log archive](/log-archive)
- [Network shares](/network-shares)
