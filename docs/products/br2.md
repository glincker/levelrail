---
title: "Levelrail BR2 Backups"
sidebarTitle: "BR2 Backups"
description: "Levelrail BR2 Backups is backup, restore and restore drills for apps, volumes and databases. A backup counts once it has restored."
"og:url": "https://docs.levelrail.com/products/br2"
product: br2
code: BR2
slug: br2
motto: "A backup counts once it has restored."
---

Levelrail BR2 Backups is backup, restore and restore drills for apps, volumes and databases. Use it to know your backups work before you need them.

**Why BR2:** One B for Backup and two R's for Restore and Rehearse.

## What it does

- Scheduled backups for databases, volumes and compose apps.
- Restore in place or as a new copy.
- Restore drills that prove a backup can be read back.
- Backup copies to a second target.
- Disaster recovery and whole server recovery guides, plus control plane backup.

## Try it

```bash
levelrail-cli backups list <database>
levelrail-cli backups drill run --backup ID
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail DB1 Databases](/products/db1): the managed database service
- [Levelrail OB1 Buckets](/products/ob1): S3 compatible object storage and volumes
- [Levelrail NC2 Nodes](/products/nc2): the node control center for every server in your fleet

## Guides

- [Backup targets, registry credentials and volumes](/backups-and-storage)
- [Prove your backups work](/prove-your-backups-work)
- [Backup copies](/backup-copies)
- [Pre-deploy database snapshots](/predeploy-snapshot)
- [Disaster recovery](/disaster-recovery)
- [Whole-server recovery](/whole-server-recovery)
- [Control plane backup and restore](/control-plane-backup)
- [Upgrade safely](/upgrade-safely)
