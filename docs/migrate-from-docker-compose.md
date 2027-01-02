---
title: "Migrate from Docker Compose to Levelrail"
sidebarTitle: "Docker Compose"
description: "Turn a docker-compose.yml into Levelrail apps and managed databases: plan, stage, copy data, verify, then switch DNS. The old stack keeps running."
"og:url": "https://docs.levelrail.com/migrate-from-docker-compose"
---

Each service in your compose file runs on Levelrail as its own app or managed database.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="--snapshot-file-is-required" /><span id="a-service-shows-unsupported" /><span id="app-cannot-find-its-database" /><span id="copy-database-data" /><span id="databases-and-the-downtime-window" /><span id="domains-and-tls" /><span id="how-do-domains-and-tls-switch-over-domains-and-tls" /><span id="how-long-is-the-downtime-window-databases-and-the-downtime-window" /><span id="pick-a-route" /><span id="plan" /><span id="prerequisites" /><span id="stage" /><span id="verify-and-switch" /><span id="volume-sizes-unknown" /><span id="what-do-i-need-before-i-start-prerequisites" /><span id="what-do-i-still-do-by-hand-what-needs-a-manual-step" /><span id="what-moves" /><span id="what-moves-to-levelrail-what-moves" /><span id="what-needs-a-manual-step" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have the compose file, and shell access to its host for data.
- Each service has an `image`. Services with only `build:` need an image pushed first.

<span id="how-do-i-run-the-migration-steps" /><span id="steps" />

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
Migrate the stack in ./docker-compose.yml to Levelrail.
Follow https://docs.levelrail.com/migrate-from-docker-compose.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --plan only and tell me which services are unsupported or are databases.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard choose **Compose file** and paste the file.
2. **Inventory** and **Preflight**: select apps and read each verdict.
3. Create managed databases (CLI step 2).
4. **Stage**: press **Stage apps**.
5. **Build and verify**: press **Verify all**.
6. **Volumes**: run the printed commands. Then add domains and switch DNS (CLI step 6).

</Tab>
<Tab title="CLI">

### 1. Plan
```bash
levelrail-cli import apps --from compose --snapshot docker-compose.yml --plan
```
You see "Plan (nothing was created)". Database images are not listed as apps.

### 2. Move databases
Create one managed database per database service, then copy. Publish the old port to the new server only.
```bash
levelrail-cli databases create --name main-db --engine postgres --version 16
export APP_MIGRATE_SOURCE_DB_PASSWORD=...
levelrail-cli migrate db-copy main-db --host old.example.com --port 5432 --user app --database app
```
The copy ends as verified after row counts match.

### 3. Stage the apps
```bash
levelrail-cli import apps --from compose --snapshot docker-compose.yml --apply
```
You see "Staged (stopped and not routed)" and a session id. Then connect each app to its new database:
```bash
levelrail-cli databases link main-db web
```
Env values that still use an old service name need updating, or pass `--map OLD_HOST=NEW_HOST` when you stage.

### 4. Verify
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

### 6. Switch DNS
Stop writers with `docker compose stop web`, repeat the copies, then:
```bash
levelrail-cli apps domains add web app.example.com
levelrail-cli apps start web
levelrail-cli migrate cutover
```
It prints `go`, `wait`, `no-go` or `switched` per domain with the record to set. After the switch, run it with `--verify`.

</Tab>
</Tabs>

<span id="how-do-i-verify-and-roll-back-verify-and-roll-back" /><span id="verify-and-roll-back" />

## Import into one project
`import compose` is the short form of the steps above, with a target project:

```bash
levelrail-cli import compose --file docker-compose.yml --project shop --dry-run
levelrail-cli import compose --file docker-compose.yml --project shop
```

The dry run creates nothing and lists, per service, what becomes an app or a managed database and what cannot be mapped:

| In the file | Result |
| --- | --- |
| `image`, `ports`, `environment`, `healthcheck` | App with its port, env and an exec health check |
| Secret-looking values | Stored as secrets and never shown. `${VAR}` secrets are left for you to set |
| Named volumes | Managed volumes, created empty |
| Bind mounts | Flagged for your decision |
| `postgres`, `mysql`, `mariadb`, `redis`, `mongo` images | Managed databases, with the env keys that point at them and the link command |
| `depends_on`, `command`, `entrypoint`, `privileged` and similar | Listed with the reason |

Without `--dry-run` the apps are staged stopped and not routed. Only the pasted file is read, and nothing runs on the host. In the dashboard, choose **Compose file** under **Migrate** and fill in **Project**. The file size cap is the `apps.compose_import_max_bytes` [runtime setting](/runtime-settings).

## Roll back
Point DNS back and `docker compose start` the old services. To remove what was staged:
```bash
levelrail-cli import apps --session SESSION_ID --rollback
```
<span id="copy-volumes" /><span id="what-does-not-move-what-does-not-move" />

## What does not move
| Item | What to do |
| --- | --- |
| Services with only `build:` | Push an image, or create the app from its git repository |
| Networks, `depends_on`, restart policy, `command` overrides | Set what matters on each app |
| Database and volume contents | Copy them with steps 2 and 5 |
| Your host proxy and certificates | Certificates are issued here once DNS points here |

<span id="choose-to-stay-if" /><span id="common-problems-and-fixes" /><span id="what-if-something-goes-wrong-common-problems-and-fixes" /><span id="when-should-i-stay-where-i-am-choose-to-stay-if" />

## FAQ
**Can I keep the stack as one unit?** Yes: `levelrail-cli compose deploy NAME -f docker-compose.yml`, see [compose apps](/compose-apps). Run `levelrail-cli compose preview -f docker-compose.yml` first, and [choose what happens to each port](/compose-apps#choose-what-happens-to-each-port) so a database is not opened by accident. Named volumes start empty.

**The file is out of date** Snapshot the running containers, see [Docker snapshot](/migration-reference#no-api-token-claim-containers-from-a-docker-snapshot).

## Reference
[Compose details](/migration-reference-docker#docker-compose), [compose apps](/compose-apps), [export back to Compose](/leave-anytime).
