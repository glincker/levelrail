---
title: "Migrate from Heroku to Levelrail"
sidebarTitle: "Heroku"
description: "Move Heroku apps, config vars, domains and Postgres data to Levelrail with a dry run first, then switch DNS while Heroku stays available."
"og:url": "https://docs.levelrail.com/migrate-from-heroku"
---

Your Heroku apps run on Levelrail with their config vars and Postgres data.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have a Heroku API key, and the Heroku CLI for the database step.
- Each app has a git repository. The importer does not copy source code.

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
export APP_IMPORT_SOURCE_TOKEN=...   # Heroku API key
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate my Heroku app my-app and its Postgres to Levelrail.
Follow https://docs.levelrail.com/migrate-from-heroku.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --dry-run only and list what needs manual work.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose **Heroku** (`/migrate?from=heroku`).
2. With no API key, **Upload app.json and Procfile** is shown first. Choose the two files from your repo, press **Preview plan**, read the findings and the dry run, then press **Apply**. With an API key, press **Use an API token instead**, enter the key and press **Discover**, tick the apps and databases and import them.
3. Connect each app's repository on its page and deploy.
4. Copy the database with the CLI (step 4).
5. Check the app, then change DNS.

</Tab>
<Tab title="CLI">

### 1. Dry run
```bash
export APP_IMPORT_SOURCE_TOKEN=...
levelrail-cli import platform heroku --dry-run
```
You see "Dry run (nothing was created)" with one row per app and add-on.

### 2. Import
```bash
levelrail-cli import platform heroku --only my-app,my-app-db --db-version postgres=16
```
Apps get config vars, secrets and custom domains. Databases are created empty. Use the names from the dry run.

### 3. Connect the code
```bash
levelrail-cli apps git-source set my-app --repo-url https://github.com/you/my-app.git --branch main --build-type railpack
levelrail-cli apps builds trigger my-app --repo https://github.com/you/my-app.git --ref main --build-type railpack
```
The build finishes in a healthy deploy. Use `--build-type dockerfile` if you have one.

### 4. Copy Postgres
Your downtime starts here: maintenance mode stops writes on Heroku.
```bash
heroku maintenance:on -a my-app
export SOURCE_DATABASE_URL="$(heroku config:get DATABASE_URL -a my-app)"
levelrail-cli databases import-hosted my-app-db --from-env SOURCE_DATABASE_URL --writes-frozen --dry-run
levelrail-cli databases import-hosted my-app-db --from-env SOURCE_DATABASE_URL --writes-frozen
levelrail-cli databases link my-app-db my-app
levelrail-cli apps apply my-app
```
The dry run is a preflight. The real run verifies the copy, and the app restarts on the new database.

### 5. Check the app
```bash
levelrail-cli apps status my-app
levelrail-cli apps logs my-app
```
The app is running and the logs show no connection errors.

### 6. Switch DNS
```bash
levelrail-cli migrate cutover
levelrail-cli migrate cutover --verify
```
The first prints the record to set per domain. Run the second after you change it.

</Tab>
</Tabs>

## Roll back
Point DNS back and run `heroku maintenance:off -a my-app`. The importer only reads Heroku. Rows written to the new database after the switch are not copied back. Remove an imported app with `levelrail-cli apps delete my-app`.

## What does not move
| Item | What to do |
| --- | --- |
| Source code and buildpack builds | Connect the repository, step 3 |
| Add-ons other than Postgres and Redis, release phase, Scheduler | Replace them, and add [scheduled jobs](/scheduled-jobs) |
| Redis data | The new Redis starts empty |

## FAQ
**My database reports no version** Pass `--db-version postgres=16` with the major version you use.

**Can I review it as files first?** `levelrail-cli import platform heroku --emit stack --out ./iac`, see [importers](/iac/importers#heroku).

## Reference
[Hosted Postgres move](/migration-reference#move-a-hosted-postgres-heroku), [hosted platform details](/migration-reference-hosted), [Heroku alternative](/heroku-alternative).
