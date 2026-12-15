---
title: "Migrate from Dokku to Levelrail"
sidebarTitle: "Dokku"
description: "Move Dokku apps to Levelrail by reading the host Docker over SSH, read-only. Copy images, volumes and databases, then switch DNS."
"og:url": "https://docs.levelrail.com/migrate-from-dokku"
---

Your Dokku apps run on Levelrail, and the importer only reads the Dokku host.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="--app-name-is-required" /><span id="build-fails-without-a-dockerfile" /><span id="check-and-switch" /><span id="copy-databases" /><span id="database-copy-cannot-connect" /><span id="databases-and-the-downtime-window" /><span id="datastore-coverage" /><span id="dokku-command-map" /><span id="domains-and-tls" /><span id="domains-are-missing-after-the-import" /><span id="how-do-domains-and-tls-switch-over-domains-and-tls" /><span id="how-long-is-the-downtime-window-databases-and-the-downtime-window" /><span id="plan-and-stage-the-app" /><span id="plan-and-stage-the-apps" /><span id="prerequisites" /><span id="set-the-domains" /><span id="set-the-image-or-repository-port-and-domains" /><span id="ssh-test-fails" /><span id="test-the-ssh-connection" /><span id="variables-missing" /><span id="what-do-i-need-before-i-start-prerequisites" /><span id="what-do-i-still-do-by-hand-what-needs-a-manual-step" /><span id="what-moves" /><span id="what-moves-to-levelrail-what-moves" /><span id="what-needs-a-manual-step" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have an SSH key for a user on the Dokku host that can use the Docker socket (`docker` group or root).
- Each app has a git repository or image for later deploys.

<span id="how-do-i-run-the-migration-steps" /><span id="steps" /><span id="the-app-has-no-image-to-run" />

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
Migrate my Dokku apps from root@dokku.example.com to Levelrail. The SSH key is at ~/.ssh/old_key.
Follow https://docs.levelrail.com/migrate-from-dokku.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --test-connection, ask me to confirm the host key fingerprint, then run --plan only.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard choose **Connect over SSH** and enter the address, user and key.
2. Press **Read host key**, compare the fingerprint with the Dokku host and confirm it.
3. Press **Test connection**, then **Read inventory**.
4. Select apps, press **Stage apps**, move images, then press **Verify all**.
5. **Volumes**: copy over SSH, or run the printed commands.
6. Add domains to each app, then switch DNS (CLI steps 4 and 6).

</Tab>
<Tab title="CLI">

### 1. Test the connection
```bash
levelrail-cli import apps --from docker-ssh --ssh root@dokku.example.com --ssh-key ~/.ssh/old_key --test-connection
```
With no `--fingerprint` it lists the host keys. Compare one on the Dokku host, then rerun with `--fingerprint SHA256:...`. You see container, volume and image counts.

### 2. Stage the apps
```bash
levelrail-cli import apps --from docker-ssh --ssh root@dokku.example.com --ssh-key ~/.ssh/old_key \
  --fingerprint SHA256:... --apply
```
You see "Staged (stopped and not routed)" and a session id. Use `--plan` instead of `--apply` to look first.

### 3. Move images and volumes
```bash
levelrail-cli import apps --session SESSION_ID --transfer-images
levelrail-cli import apps --session SESSION_ID --copy-volumes
levelrail-cli import apps --session SESSION_ID --verify
```
Images are checked after loading, volumes report file counts, and each app ends `verified` and stopped.

### 4. Add domains
Dokku keeps domains in its own config, which is not read.
```bash
levelrail-cli apps domains add blog blog.example.com
levelrail-cli domains check blog blog.example.com
```
The check shows what DNS still needs.

### 5. Move databases
Expose the Dokku service to the new server only, create a managed database and copy.
```bash
dokku postgres:expose mydb 5433        # on the Dokku host
levelrail-cli databases create --name main-db --engine postgres --version 16
export APP_MIGRATE_SOURCE_DB_PASSWORD=...
levelrail-cli migrate db-copy main-db --host dokku.example.com --port 5433 --user postgres --database mydb
levelrail-cli databases link main-db blog
```
The copy ends as verified. Run `dokku postgres:unexpose mydb` afterwards.

### 6. Switch DNS
Stop the Dokku app with `dokku ps:stop APP`, repeat the data copies, then:
```bash
levelrail-cli apps start blog
levelrail-cli migrate cutover
```
It prints `go`, `wait`, `no-go` or `switched` per domain with the record to set. After you change DNS, run it again with `--verify`.

</Tab>
</Tabs>

<span id="how-do-i-verify-and-roll-back-verify-and-roll-back" /><span id="verify-and-roll-back" />

## Roll back
Point DNS back at the Dokku host and run `dokku ps:start APP`. To remove what was staged:
```bash
levelrail-cli import apps --session SESSION_ID --rollback
```
<span id="dump-the-env-on-the-dokku-host" /><span id="fallback-env-dump-for-one-app" /><span id="move-images-and-volumes" /><span id="what-does-not-move-what-does-not-move" />

## What does not move
| Item | What to do |
| --- | --- |
| Domains, cron, plugin config, Procfile process types | Add them by hand. `levelrail-cli import config` reads a `Procfile` offline |
| Heroku buildpacks | Build with a Dockerfile or Railpack |
| Dokku certificates and deploy history | Certificates are issued here once DNS points here |

<span id="choose-to-stay-if" /><span id="common-problems-and-fixes" /><span id="what-if-something-goes-wrong-common-problems-and-fixes" /><span id="when-should-i-stay-where-i-am-choose-to-stay-if" />

## FAQ
**No SSH login to give?** Import one app's variables from a dump, see [env dump](/migration-reference-docker#dokku-env-dump).

**Want domains, port, storage and scale from a dump?** Paste the combined output of these commands (no host contact). Several apps work in one paste:
```bash
dokku apps:list
dokku config:export APP
dokku domains:report APP
dokku ports:report APP
dokku storage:report APP
dokku ps:report APP
dokku builder:report APP
dokku git:report APP
dokku postgres:links DB   # or redis:links DB, optional
```
Echo each command line with a leading `$ ` so the output is matched to its app. Anything that cannot move, such as Let's Encrypt certificates or nginx settings, shows up as a note with a manual step.

**Where did my Dokku commands go?** See the [command map](/migration-reference-docker#dokku-command-map).

**The SSH test fails** See [failures and fixes](/migrate-over-ssh#failures-and-their-fixes).

## Reference
[Migrate over SSH](/migrate-over-ssh), [Dokku details](/migration-reference-docker), [datastore coverage](/migration-reference-docker#datastore-coverage).
