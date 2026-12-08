---
title: "Migrate from Coolify to Levelrail"
sidebarTitle: "Coolify"
description: "Move Coolify apps, env vars, domains and databases to Levelrail while Coolify keeps serving. Plan, stage, verify, then switch one domain at a time."
"og:url": "https://docs.levelrail.com/migrate-from-coolify"
---

Your Coolify apps run on Levelrail, and each domain switches only when you say so.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="a-name-is-taken" /><span id="a-whole-server" /><span id="apply-journal" /><span id="copy-databases" /><span id="cut-over" /><span id="cutover-reports-block" /><span id="database-copy-says-failed-with-differing-tables" /><span id="databases" /><span id="domains-and-tls" /><span id="downtime-window" /><span id="exit-report-and-cutover-checklist" /><span id="exit-report-and-cutover-checklist-exit-report-and-cutover-checklist" /><span id="how-are-databases-copied-databases" /><span id="how-do-domains-and-tls-switch-over-domains-and-tls" /><span id="how-long-is-the-downtime-window-downtime-window" /><span id="one-database" /><span id="pg_dump-refuses-the-server" /><span id="plan" /><span id="prerequisites" /><span id="retire-coolify" /><span id="secrets-show-as-empty" /><span id="stage" /><span id="the-import-url-is-refused" /><span id="verify" /><span id="what-do-i-need-before-i-start-prerequisites" /><span id="what-do-i-still-do-by-hand-what-needs-a-manual-step" /><span id="what-moves" /><span id="what-moves-to-levelrail-what-moves" /><span id="what-needs-a-manual-step" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works. On the same server as Coolify, follow [same server](/migrate-same-server) too.
- You have a Coolify API token with `read:sensitive`, or secret values come back empty.
- The Levelrail server can reach your Coolify URL. For a private address, see [private networks](/migration-reference#reaching-a-source-on-a-private-network).

<span id="how-do-i-run-the-migration-steps" /><span id="resume-or-undo-an---apply-run-apply-journal" /><span id="steps" />

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the tokens yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
export APP_IMPORT_SOURCE_TOKEN=...   # Coolify token
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` checks the setup and prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate my apps from Coolify at https://coolify.example.com to Levelrail.
Follow https://docs.levelrail.com/migrate-from-coolify.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
My tokens are already in the environment. Never print them or ask me to paste them.
Start with --plan only and explain every verdict.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on Coolify.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard pick Coolify, enter the URL and token, press **Test connection**, then **Read inventory**.
2. **Inventory** and **Preflight**: select apps and read each verdict. Create and copy databases first (CLI step 2).
3. **Stage**: press **Stage apps**. Apps appear stopped and unrouted.
4. **Move images** has nothing to do for a Coolify API import. In **Build and verify**, press **Verify all**.
5. **Volumes**: press **Show commands**, run them, tick each volume.
6. **Cutover**: open **Guided cutover** per app, run **Dry run**, then **Switch traffic**. **Safe to delete** tells you when Coolify can go.

</Tab>
<Tab title="CLI">

### 1. Plan
```bash
export APP_IMPORT_SOURCE_TOKEN=...
levelrail-cli import apps --from coolify --url https://coolify.example.com --plan
```
You see "Plan (nothing was created)" and one row per app with a verdict: `ready`, `ready-with-notes`, `needs-attention` or `unsupported`, with the reason.

### 2. Move databases
`import apps` moves apps only. Create each database, then copy its data. The Levelrail server must reach the source database port.
```bash
levelrail-cli import platform coolify --url https://coolify.example.com --only main-db
export APP_MIGRATE_SOURCE_DB_PASSWORD=...
levelrail-cli migrate db-copy main-db --host db.old.example.com --user app --database app
```
The first command creates an empty database. The copy ends as verified after row counts match.

### 3. Stage the apps
```bash
levelrail-cli import apps --from coolify --url https://coolify.example.com --apply --only web,api --accept-suggested-maps
```
You see "Staged (stopped and not routed)" and a session id starting `appimp-`. Env values that name a moved database are rewritten when a mapping is suggested. Otherwise add `--map OLD_HOST=NEW_HOST`.

### 4. Build and verify
```bash
levelrail-cli import apps --session SESSION_ID --verify
```
Each app is built or pulled, started until healthy, then **stopped again**. Each row ends `verified` or `verify-failed` with the reason. While it runs, the app uses the env you staged, so check database hosts first.

### 5. Copy volumes
Skip this if no app has a volume.
```bash
levelrail-cli migrate volumes --source root@old.example.com
```
Run the printed `rsync` commands as root on the Levelrail node, once now and once more right before cutover. Tick them in the dashboard's **Volumes** step.

### 6. Cut over, one app at a time
Lower the DNS TTL a day ahead. Pause writes on Coolify and repeat the database copy first.
```bash
levelrail-cli import cutover plan --session SESSION_ID --app web
levelrail-cli import cutover run --session SESSION_ID --app web --dry-run
levelrail-cli import cutover run --session SESSION_ID --app web --confirm web
```
The dry run starts the app, probes it through this server and stops it. The confirmed run switches traffic, checks the public name and rolls back by itself if the check fails. The plan can warn about data copied outside the dashboard. Read each warning, then add `--accept-warnings`.

</Tab>
</Tabs>

## Roll back
```bash
levelrail-cli import cutover rollback --session SESSION_ID --app web   # after a switch
levelrail-cli import apps --session SESSION_ID --rollback              # remove staged apps
```
Coolify is only read, so it still has everything. Data written on Levelrail after the switch is not copied back.

<span id="copy-volumes" /><span id="image-move-fails-on-a-remote-node" /><span id="move-images-built-on-the-coolify-host" /><span id="what-does-not-move" /><span id="what-does-not-move-what-does-not-move" />

## What does not move with these steps
| Item | What to do |
| --- | --- |
| One-click services and Docker Compose apps | [Stage them as Compose files](/coolify-service-to-compose) |
| Base directory edge cases, start command, deploy hooks, webhooks, proxy rules | Set them by hand, or see the [`migrate coolify` path](/migration-reference-coolify-dokploy) |
| Certificates, DNS records, history, logs, metrics | Certificates are issued here once DNS points here |
| Backup schedules and S3 destinations | Recreate them, see [backups](/backups-and-storage) |

<span id="choose-to-stay-if" /><span id="common-problems-and-fixes" /><span id="what-if-something-goes-wrong-common-problems-and-fixes" /><span id="when-should-i-stay-where-i-am-choose-to-stay-if" />

## FAQ
**Will my apps have downtime?** Stateless apps should not notice. Databases need a write pause for the last copy. See the [downtime table](/migrate-to-levelrail#what-stays-online-during-the-move).

**Why did secrets come back empty?** Create a token with `read:sensitive` and plan again, or set the values on the staged app.

**When can I delete Coolify?** After a full traffic cycle and a tested backup. Save the record first with `levelrail-cli import apps --session SESSION_ID --receipt`, and keep Coolify's `APP_KEY` and a dump of its database.

## Reference
[Migration reference](/migration-reference), [Coolify and Dokploy details](/migration-reference-coolify-dokploy), [exit report and gaps](/coolify-exit-gap-report#exit-report-and-cutover-checklist), [move images from the Docker host](/migration-reference#move-images-built-on-the-old-host).
