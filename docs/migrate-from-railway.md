---
title: "Migrate from Railway to Levelrail"
sidebarTitle: "Railway"
description: "Move a Railway service to Levelrail: read railway.toml for settings, deploy the repo, load variables and data, then switch DNS."
"og:url": "https://docs.levelrail.com/migrate-from-railway"
---

Your Railway service runs on Levelrail, built from the same code.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** The importer reads the config file, not your account.
</Note>

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have the repository, and `railway.toml` or `railway.json` if you use one.
- You saved your service variables into `railway.env`, outside git.

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate the Railway service in this repository to Levelrail. Its variables are in ./railway.env, do not print that file.
Follow https://docs.levelrail.com/migrate-from-railway.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start by running the file reader and a deploy dry run, and list what needs manual work.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="CLI">

### 1. Read your config
```bash
levelrail-cli import railway railway.toml
```
It prints documents and notes: start command, health path, replicas, cron. It reads no variable values and changes nothing.

### 2. Deploy the code
```bash
levelrail-cli deploy . --app web --dry-run
levelrail-cli deploy . --app web
```
The dry run lists the files. The deploy builds them and follows the build. `.env` and key files are not uploaded.

### 3. Load variables
```bash
levelrail-cli apps env import web --file railway.env --dry-run
levelrail-cli apps env import web --file railway.env --apply
```
Only key names are printed. Secret-looking keys go to the secret store. Delete `railway.env` afterwards.

### 4. Move the database
Stop writes on Railway, then:
```bash
levelrail-cli databases create --name main-db --engine postgres --version 16
pg_dump --format=custom --no-owner "$RAILWAY_DATABASE_URL" > main.dump
levelrail-cli databases import main-db --in main.dump
levelrail-cli databases link main-db web
levelrail-cli apps apply web
```
The app restarts on the new database. Delete `main.dump` afterwards.

### 5. Check the app
```bash
levelrail-cli apps status web
levelrail-cli apps logs web
```
The app is running. Add the health path and cron from step 1 if you need them.

### 6. Add the domain and switch
```bash
levelrail-cli domains add web app.example.com --dns off
levelrail-cli domains check web app.example.com
```
The first prints the record to create. The second passes once DNS points here.

</Tab>
</Tabs>

## Roll back
Point DNS back at Railway, which these steps do not change. Remove the app with `levelrail-cli apps delete web`.

## What does not move
| Item | What to do |
| --- | --- |
| Variables and secrets | Step 3 |
| Database and volume data | Dump and restore, or [import volumes](/migration-reference-hosted#data-and-disks) |
| Private networking names, PR environments | Update hostnames, enable [previews](/preview-environments) |

## FAQ
**Can the importer read my Railway account?** No. It reads the config file only.

**My project has several services** Repeat the steps per service with its own app name.

## Reference
[Importers](/iac/importers#railway-config), [hosted platform details](/migration-reference-hosted), [Railway alternative](/railway-alternative).
