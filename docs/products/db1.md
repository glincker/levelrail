---
title: "Levelrail DB1 Databases"
sidebarTitle: "DB1 Databases"
description: "Levelrail DB1 Databases is the managed database service. Your data, backed up before you ask."
"og:url": "https://docs.levelrail.com/products/db1"
product: db1
code: DB1
slug: db1
motto: "Your data, backed up before you ask."
---

Levelrail DB1 Databases is the managed database service. Use it when an app needs Postgres, MySQL, Redis or another engine without running it by hand.

**Why DB1:** DB is the short form of database, and the 1 means one service for every engine.

## What it does

- Create a database from the dashboard, CLI or API.
- Link a database to an app so the connection details arrive as environment variables.
- Backups, point in time recovery and restore checks.
- Version upgrades and a branch per pull request.
- Connect to external databases you already run.

## Try it

```bash
levelrail-cli databases create --name NAME --engine ENGINE
levelrail-cli pitr enable <database>
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail BR2 Backups](/products/br2): backup, restore and restore drills for apps, volumes and databases
- [Levelrail SK1 Secrets](/products/sk1): the secret keeper: secrets, rotation and the credential broker
- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback

## Guides

- [Managed databases from the command line](/managed-databases)
- [Managing databases](/managing-databases)
- [Connecting apps to databases](/connecting-apps-to-databases)
- [Back up and restore databases](/database-backup-and-restore)
- [PostgreSQL read copies](/postgres-read-copies)
- [Database upgrades](/database-upgrades)
- [Database branch per pull request](/database-branch-per-pull-request)
- [External databases](/external-databases)
