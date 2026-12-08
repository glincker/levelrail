---
title: "Migrate from Dokploy to Levelrail"
sidebarTitle: "Dokploy"
description: "Move Dokploy apps, env vars, domains and databases to Levelrail while Dokploy keeps serving. Plan, stage, verify, then switch one domain at a time."
"og:url": "https://docs.levelrail.com/migrate-from-dokploy"
---

Your Dokploy apps run on Levelrail, and each domain switches only when you say so.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="401-from-dokploy" /><span id="app-shows-as-unsupported" /><span id="apply-journal" /><span id="check-and-switch" /><span id="compose-stacks" /><span id="copy-databases" /><span id="database-copy-fails" /><span id="databases-and-the-downtime-window" /><span id="domain-shows-wait" /><span id="domains-and-tls" /><span id="how-do-domains-and-tls-switch-over-domains-and-tls" /><span id="how-long-is-the-downtime-window-databases-and-the-downtime-window" /><span id="import" /><span id="import-optionally-a-subset" /><span id="plan-with-fixes" /><span id="prerequisites" /><span id="the-url-is-refused" /><span id="what-do-i-need-before-i-start-prerequisites" /><span id="what-do-i-still-do-by-hand-what-needs-a-manual-step" /><span id="what-moves" /><span id="what-moves-to-levelrail-what-moves" /><span id="what-needs-a-manual-step" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have a Dokploy API key.
- The Levelrail server can reach the old URL. For a private address, see [private networks](/migration-reference#reaching-a-source-on-a-private-network).

<span id="dashboard-extras" /><span id="dry-run" /><span id="how-do-i-run-the-migration-steps" /><span id="import-backups-and-alert-channels-from-the-dashboard-dashboard-extras" /><span id="resume-or-undo-an---apply-run-apply-journal" /><span id="steps" />

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
export APP_IMPORT_SOURCE_TOKEN=...   # Dokploy API key
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate my apps from Dokploy at https://dokploy.example.com to Levelrail.
Follow https://docs.levelrail.com/migrate-from-dokploy.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --plan only and explain every verdict.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard pick Dokploy, enter the URL and API key, press **Test connection**, then **Read inventory**.
2. **Inventory** and **Preflight**: select apps and read each verdict. Create and copy databases first (see the CLI tab).
3. **Stage**: press **Stage apps**. Apps appear stopped and unrouted.
4. **Build and verify**: press **Verify all**.
5. **Volumes**: press **Show commands**, run them, tick each volume.
6. **Cutover**: open **Guided cutover** per app, run **Dry run**, then **Switch traffic**. **Safe to delete** tells you when the old server can go.

</Tab>
<Tab title="CLI">

### 1. Plan
```bash
export APP_IMPORT_SOURCE_TOKEN=...
levelrail-cli import apps --from dokploy --url https://dokploy.example.com --plan
```
You see "Plan (nothing was created)" and one row per app with a verdict and reason.

### 2. Move databases
`import apps` moves apps only. Create each database, then copy its data. The Levelrail server must reach the source database port.
```bash
levelrail-cli import platform dokploy --url https://dokploy.example.com --only main-db
export APP_MIGRATE_SOURCE_DB_PASSWORD=...
levelrail-cli migrate db-copy main-db --host db.old.example.com --user app --database app
```
The first command creates an empty database. The copy ends as verified after row counts match.

### 3. Stage the apps
```bash
levelrail-cli import apps --from dokploy --url https://dokploy.example.com --apply --only web,api --accept-suggested-maps
```
You see "Staged (stopped and not routed)" and a session id starting `appimp-`. If an env value still names an old database host, add `--map OLD_HOST=NEW_HOST`.

### 4. Build and verify
```bash
levelrail-cli import apps --session SESSION_ID --verify
```
Each app is built or pulled, started until healthy, then **stopped again**. Each row ends `verified` or `verify-failed` with the reason. The app runs with the env you staged, so check database hosts first.

### 5. Copy volumes
Skip this if no app has a volume.
```bash
levelrail-cli migrate volumes --source root@old.example.com
```
Run the printed `rsync` commands as root on the Levelrail node, once now and once more right before cutover.

### 6. Cut over, one app at a time
Lower the DNS TTL a day ahead. Pause writes on the old app and repeat any data copy first.
```bash
levelrail-cli import cutover plan --session SESSION_ID --app web
levelrail-cli import cutover run --session SESSION_ID --app web --dry-run
levelrail-cli import cutover run --session SESSION_ID --app web --confirm web
```
The dry run starts the app, probes it through this server and stops it. The confirmed run switches traffic and rolls back by itself if the public check fails. Read any warning before you add `--accept-warnings`.

</Tab>
</Tabs>

<span id="how-do-i-verify-and-roll-back-verify-and-roll-back" /><span id="verify-and-roll-back" />

## Roll back
```bash
levelrail-cli import cutover rollback --session SESSION_ID --app web   # after a switch
levelrail-cli import apps --session SESSION_ID --rollback              # remove staged apps
```
The old server is only read, so it still has everything. Data written on Levelrail after the switch is not copied back.

<span id="copy-volumes" /><span id="what-does-not-move-what-does-not-move" />

## What does not move
| Item | What to do |
| --- | --- |
| Compose stacks, preview limits, redirects, basic auth, backup targets, alert channels | Use the [`migrate dokploy` path](/migration-reference-coolify-dokploy) or set them by hand |
| Scheduled jobs | Check the plan, and recreate missing ones as [scheduled jobs](/scheduled-jobs) |
| Apps uploaded as an archive, Swarm placement and overlay networks | Deploy from git or an image |
| Certificates, DNS records, history, logs, metrics | Certificates are issued here once DNS points here |

<span id="choose-to-stay-if" /><span id="common-problems-and-fixes" /><span id="what-if-something-goes-wrong-common-problems-and-fixes" /><span id="when-should-i-stay-where-i-am-choose-to-stay-if" />

## FAQ
**Will my apps have downtime?** Stateless apps should not notice. Databases need a write pause for the last copy. See the [downtime table](/migrate-to-levelrail#what-stays-online-during-the-move).

**Dokploy returns 401** Create a new API key and export it again.

**The URL is refused** Private addresses are blocked until you [allow them](/migration-reference#reaching-a-source-on-a-private-network).

## Reference
[Migration reference](/migration-reference), [Coolify and Dokploy details](/migration-reference-coolify-dokploy), [same server](/migrate-same-server).
