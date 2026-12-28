---
title: "Migrate from Easypanel to Levelrail"
sidebarTitle: "Easypanel"
description: "Turn an Easypanel project export, or a docker inspect snapshot of the host, into Levelrail apps and databases."
"og:url": "https://docs.levelrail.com/migrate-from-easypanel"
---

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You saved a project export with its `services` list, or `docker inspect` output of the Easypanel host, as `export.json`. Treat it as secret: it can hold variable values.

## 1. Dry run
```bash
levelrail-cli import platform easypanel --file export.json --dry-run
```
The report lists what would be created and what needs manual work. Nothing is written.

## 2. Import
```bash
levelrail-cli import platform easypanel --file export.json
```
Databases and volumes are created empty. Secret values the source does not return must be added afterwards. Running it again skips what was already imported.

## 3. Move the data
Stop writes on Easypanel, dump each database with its own tools, then load it with `levelrail-cli databases import NAME --in FILE`.

## 4. Check and switch
```bash
levelrail-cli apps status APP
levelrail-cli apps logs APP
levelrail-cli domains add APP app.example.com --dns off
levelrail-cli domains check APP app.example.com
```
The first domain command prints the record to create. The second passes once DNS points here.

## Roll back
Point DNS back at Easypanel, which these steps do not change. Delete the imported app with `levelrail-cli apps delete APP`.

## What does not move
- Database and volume data, and file mounts.
- Domains kept in the Easypanel proxy files, when you use the `docker inspect` input.

## Reference
[All migration guides](/migrate-to-levelrail), [what the importers read](/migration-reference-hosted).
