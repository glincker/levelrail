---
title: "Migrate from CapRover to Levelrail"
sidebarTitle: "CapRover"
description: "Move CapRover apps, env vars, domains and volumes to Levelrail. Give each app a git repo or registry image, verify, then switch one domain at a time."
"og:url": "https://docs.levelrail.com/migrate-from-caprover"
---

Your CapRover apps run on Levelrail, built from a git repository or a registry image.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="an-app-has-no-image" /><span id="database-copy-cannot-connect" /><span id="databases-and-the-downtime-window" /><span id="domain-not-imported" /><span id="domains-and-tls" /><span id="give-each-app-a-source-and-build" /><span id="how-do-domains-and-tls-switch-over-domains-and-tls" /><span id="how-long-is-the-downtime-window-databases-and-the-downtime-window" /><span id="import" /><span id="login-fails" /><span id="prerequisites" /><span id="what-do-i-need-before-i-start-prerequisites" /><span id="what-do-i-still-do-by-hand-what-needs-a-manual-step" /><span id="what-moves" /><span id="what-moves-to-levelrail-what-moves" /><span id="what-needs-a-manual-step" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have the CapRover password, and a git repository or registry image per app. CapRover does not expose the images it built.
- The Levelrail server can reach the old URL. For a private address, see [private networks](/migration-reference#reaching-a-source-on-a-private-network).

<span id="dry-run" /><span id="how-do-i-run-the-migration-steps" /><span id="steps" />

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
export APP_IMPORT_SOURCE_TOKEN=...   # CapRover password
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate my apps from CapRover at https://captain.example.com to Levelrail.
Follow https://docs.levelrail.com/migrate-from-caprover.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --plan only, and list the apps that have no repository or image.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard pick CapRover, enter the URL and password, press **Test connection**, then **Read inventory**.
2. **Inventory** and **Preflight**: select apps and read each verdict. Create and copy databases first (see the CLI tab).
3. **Stage**: press **Stage apps**. Apps appear stopped and unrouted.
4. **Build and verify**: press **Verify all**.
5. **Volumes**: press **Show commands**, run them, tick each volume.
6. **Cutover**: open **Guided cutover** per app, run **Dry run**, then **Switch traffic**. **Safe to delete** tells you when the old server can go.

</Tab>
<Tab title="CLI">

### 1. Plan
```bash
export APP_IMPORT_SOURCE_TOKEN=...   # the CapRover password
levelrail-cli import apps --from caprover --url https://captain.example.com --plan
```
You see "Plan (nothing was created)". Apps with no repository or image say so in the reason.

### 2. Stage the apps
```bash
levelrail-cli import apps --from caprover --url https://captain.example.com --apply --only blog,api
```
You see "Staged (stopped and not routed)" and a session id starting `appimp-`.

### 3. Give each app a source
Only for apps without a connected repository. Use one of these.
```bash
levelrail-cli apps git-source set blog --repo-url https://github.com/you/blog.git --branch main --build-type dockerfile
levelrail-cli apps deploy blog --image registry.example.com/you/blog:1.0
```
The app now has something to build or pull.

### 4. Move databases
CapRover databases are ordinary apps, so create a managed database of the same engine and copy into it.
```bash
levelrail-cli databases create --name main-db --engine postgres --version 16
export APP_MIGRATE_SOURCE_DB_PASSWORD=...
levelrail-cli migrate db-copy main-db --host db.old.example.com --user app --database app
levelrail-cli databases link main-db blog
```
The copy ends as verified. The app gets the new connection variable.

### 5. Verify and copy volumes
```bash
levelrail-cli import apps --session SESSION_ID --verify
```
Each app is built or pulled, started until healthy, then **stopped again**. Each row ends `verified` or `verify-failed` with the reason. The app runs with the env you staged, so check database hosts first.

Then copy volumes.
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

<span id="copy-volumes-check-switch" /><span id="move-database-data" /><span id="what-does-not-move-what-does-not-move" />

## What does not move
| Item | What to do |
| --- | --- |
| Images built on CapRover | Rebuild from source or push to a registry |
| One-click apps and `captain-definition` files | Recreate them, see the [feature map](/caprover-alternative) |
| Pre-deploy script, node pin, deploy token, raw port mappings | Set them on the app by hand |
| Health checks | CapRover has none, so add a readiness path |
| Certificates, DNS records, history, logs, metrics | Certificates are issued here once DNS points here |

<span id="choose-to-stay-if" /><span id="common-problems-and-fixes" /><span id="what-if-something-goes-wrong-common-problems-and-fixes" /><span id="when-should-i-stay-where-i-am-choose-to-stay-if" />

## FAQ
**Will my apps have downtime?** Stateless apps should not notice. Databases need a write pause for the last copy. See the [downtime table](/migrate-to-levelrail#what-stays-online-during-the-move).

**Login fails** Use the password, not a token, and check the URL scheme.

**A domain is missing** The app was not exposed in CapRover. Add it with `levelrail-cli apps domains add`.

## Reference
[Migration reference](/migration-reference), [Coolify and Dokploy details](/migration-reference-coolify-dokploy), [same server](/migrate-same-server).
