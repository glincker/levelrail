---
title: "Migrate from Render to Levelrail"
sidebarTitle: "Render"
description: "Move Render services, env vars, domains, Postgres data and disks to Levelrail with a dry run first, then switch DNS while Render stays up."
"og:url": "https://docs.levelrail.com/migrate-from-render"
---

Your Render services run on Levelrail with their env vars and data.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="1-inventory-what-render-holds" /><span id="3-concept-mapping" /><span id="4-environment-variables-and-secrets" /><span id="5-build-start-commands-and-cron-jobs" /><span id="6-databases-and-disks" /><span id="7-domains-and-dns-cutover" /><span id="checklist" /><span id="see-also" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have a Render API key.
- You have the external Postgres URL from Render if you use its database.

<span id="2-run-the-importer" />

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
export APP_IMPORT_SOURCE_TOKEN=...   # Render API key
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate my Render services to Levelrail.
Follow https://docs.levelrail.com/migrate-from-render.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --dry-run only and list what needs manual work.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="CLI">

### 1. Dry run
```bash
export APP_IMPORT_SOURCE_TOKEN=...
levelrail-cli import platform render --dry-run
```
You see "Dry run (nothing was created)" and what needs manual work.

### 2. Import
```bash
levelrail-cli import platform render --only my-web,shop-db --db-version postgres=16
```
Apps, env vars and domains are created. Databases and disks are empty.

### 3. Build each app
```bash
levelrail-cli apps git-source set my-web --repo-url https://github.com/you/web.git --branch main --build-type dockerfile
levelrail-cli apps builds trigger my-web --repo https://github.com/you/web.git --ref main
```
The build finishes in a healthy deploy. Without a Dockerfile, use `--build-type railpack` on both commands.

### 4. Copy Postgres
Stop writes on Render, then:
```bash
pg_dump --format=custom --no-owner "$RENDER_DATABASE_URL" > shop.dump
levelrail-cli databases import shop-db --in shop.dump
levelrail-cli databases link shop-db my-web
levelrail-cli apps apply my-web
```
The app restarts on the new database. Delete `shop.dump` afterwards.

### 5. Copy disks and add cron jobs
Pack each disk into a `tar.gz` on Render, then:
```bash
levelrail-cli apps stop my-web
levelrail-cli apps volumes import my-web data --in disk.tar.gz
levelrail-cli apps start my-web
levelrail-cli jobs create my-web nightly --schedule "0 3 * * *" -- python report.py
```
The import reports what it wrote. Test the job with `levelrail-cli jobs run my-web nightly`.

### 6. Switch DNS
```bash
levelrail-cli migrate cutover
levelrail-cli migrate cutover --verify
```
The first prints the record to set per domain. Run the second after you change it.

</Tab>
</Tabs>

## Roll back
Point DNS back at Render. The importer only reads Render. Rows written to the new database after the switch are not copied back.

<span id="8-limits-and-gaps" />

## What does not move
| Item | What to do |
| --- | --- |
| Cron jobs, environment groups, pre-deploy commands | Recreate them, see [mapping](/migration-reference-hosted#render) |
| Autoscaling and preview settings | Set them on the app |
| Render private networking, edge and region names | Check [private networks](/private-networks) and pick nodes |

## FAQ
**I have a `render.yaml`** `levelrail-cli import render render.yaml` prints reviewable documents, including cron jobs.

**A secret is missing** Values Render generated cannot be read back. Set a new one with `levelrail-cli apps secrets set`.

## Reference
[Render mapping](/migration-reference-hosted#render), [importers](/iac/importers), [domains](/domains-and-ingress).
