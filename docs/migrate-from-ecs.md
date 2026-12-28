---
title: "Migrate from AWS ECS to Levelrail"
sidebarTitle: "AWS ECS"
description: "Turn pasted ECS task definitions into Levelrail apps. The importer reads a file and never calls AWS."
"og:url": "https://docs.levelrail.com/migrate-from-ecs"
---

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You saved the task definition: `aws ecs describe-task-definition --task-definition NAME > task-definition.json`.

## 1. Dry run
```bash
levelrail-cli import platform ecs --file task-definition.json --dry-run
```
The report lists what would be created and what needs manual work. Nothing is written.

## 2. Import
```bash
levelrail-cli import platform ecs --file task-definition.json
```
Databases and volumes are created empty. Secret values the source does not return must be added afterwards. Running it again skips what was already imported.

## 3. Move the data
Stop writes on AWS ECS, dump each database with its own tools, then load it with `levelrail-cli databases import NAME --in FILE`.

## 4. Check and switch
```bash
levelrail-cli apps status APP
levelrail-cli apps logs APP
levelrail-cli domains add APP app.example.com --dns off
levelrail-cli domains check APP app.example.com
```
The first domain command prints the record to create. The second passes once DNS points here.

## Roll back
Point DNS back at AWS ECS, which these steps do not change. Delete the imported app with `levelrail-cli apps delete APP`.

## What does not move
- Services: set replicas, domains and load balancing on Levelrail.
- Secrets Manager and Parameter Store values, and `environmentFiles` kept in S3.
- Volume data.

## Reference
[All migration guides](/migrate-to-levelrail), [what the importers read](/migration-reference-hosted).
