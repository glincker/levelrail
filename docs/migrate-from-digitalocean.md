---
title: "Migrate from DigitalOcean App Platform to Levelrail"
sidebarTitle: "DigitalOcean App Platform"
description: "Read DigitalOcean App Platform apps through the API or a connected cloud account, then create them on Levelrail."
"og:url": "https://docs.levelrail.com/migrate-from-digitalocean"
---

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You exported an API token for the old platform as `APP_IMPORT_SOURCE_TOKEN`. It goes to your control plane in the request body and is never stored.
- Or skip the token and pass `--cloud-account ID` for a connected DigitalOcean account.

## 1. Dry run
```bash
levelrail-cli import platform digitalocean --dry-run
```
The report lists what would be created and what needs manual work. Nothing is written.

## 2. Import
```bash
levelrail-cli import platform digitalocean
```
Databases and volumes are created empty. Secret values the source does not return must be added afterwards. Running it again skips what was already imported.

## 3. Move the data
Stop writes on DigitalOcean App Platform, dump each database with its own tools, then load it with `levelrail-cli databases import NAME --in FILE`.

## 4. Check and switch
```bash
levelrail-cli apps status APP
levelrail-cli apps logs APP
levelrail-cli domains add APP app.example.com --dns off
levelrail-cli domains check APP app.example.com
```
The first domain command prints the record to create. The second passes once DNS points here.

## Roll back
Point DNS back at DigitalOcean App Platform, which these steps do not change. Delete the imported app with `levelrail-cli apps delete APP`.

## What does not move
- Database data.
- Values the API does not return: add them after the import.

To read a `.do/app.yaml` without a token, use [the file importer](/iac/importers).

## Reference
[All migration guides](/migrate-to-levelrail), [what the importers read](/migration-reference-hosted).
