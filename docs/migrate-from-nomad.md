---
title: "Migrate from Nomad to Levelrail"
sidebarTitle: "Nomad"
description: "Turn Nomad job JSON into Levelrail apps and databases. The importer reads a file and never calls Nomad."
"og:url": "https://docs.levelrail.com/migrate-from-nomad"
---

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You saved the job as JSON: `nomad job inspect JOB > export.json`. HCL files are not read.

## 1. Dry run
```bash
levelrail-cli import platform nomad --file export.json --dry-run
```
The report lists what would be created and what needs manual work. Nothing is written.

## 2. Import
```bash
levelrail-cli import platform nomad --file export.json
```
Databases and volumes are created empty. Secret values the source does not return must be added afterwards. Running it again skips what was already imported.

## 3. Move the data
Stop writes on Nomad, dump each database with its own tools, then load it with `levelrail-cli databases import NAME --in FILE`.

## 4. Check and switch
```bash
levelrail-cli apps status APP
levelrail-cli apps logs APP
levelrail-cli domains add APP app.example.com --dns off
levelrail-cli domains check APP app.example.com
```
The first domain command prints the record to create. The second passes once DNS points here.

## Roll back
Point DNS back at Nomad, which these steps do not change. Delete the imported app with `levelrail-cli apps delete APP`.

## What does not move
- `template` blocks, often Vault or Consul values, and Nomad variables.
- CPU limits given in MHz.
- Volume and database data.

## Reference
[All migration guides](/migrate-to-levelrail), [what the importers read](/migration-reference-hosted).
