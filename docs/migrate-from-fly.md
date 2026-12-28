---
title: "Migrate from Fly.io to Levelrail"
sidebarTitle: "Fly.io"
description: "Read the apps of a Fly.io organization through its API, review a dry run, then create them on Levelrail."
"og:url": "https://docs.levelrail.com/migrate-from-fly"
---

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You exported an API token for the old platform as `APP_IMPORT_SOURCE_TOKEN`. It goes to your control plane in the request body and is never stored.

## 1. Dry run
```bash
levelrail-cli import platform fly --team ORG_SLUG --dry-run
```
The report lists what would be created and what needs manual work. Nothing is written.

## 2. Import
```bash
levelrail-cli import platform fly --team ORG_SLUG
```
Databases and volumes are created empty. Secret values the source does not return must be added afterwards. Running it again skips what was already imported.

## 3. Move the data
Stop writes on Fly.io, dump each database with its own tools, then load it with `levelrail-cli databases import NAME --in FILE`.

## 4. Check and switch
```bash
levelrail-cli apps status APP
levelrail-cli apps logs APP
levelrail-cli domains add APP app.example.com --dns off
levelrail-cli domains check APP app.example.com
```
The first domain command prints the record to create. The second passes once DNS points here.

## Roll back
Point DNS back at Fly.io, which these steps do not change. Delete the imported app with `levelrail-cli apps delete APP`.

## What does not move
- Images in the Fly registry: push them elsewhere or deploy from the repository.
- Volume data.
- Fly secret values, which the API never returns.

To read a `fly.toml` without a token, use [the file importer](/iac/importers).

## Reference
[All migration guides](/migrate-to-levelrail), [what the importers read](/migration-reference-hosted).
