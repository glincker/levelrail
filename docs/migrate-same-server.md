---
title: "Migrate to Levelrail on the same server"
sidebarTitle: "Same server"
description: "Install Levelrail beside Coolify, Dokploy or CapRover, stage and verify your apps, then take over ports 80 and 443 with a rollback."
"og:url": "https://docs.levelrail.com/migrate-same-server"
---

Levelrail replaces your old platform on the same machine, and takes ports 80 and 443 only at the end.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Take a server snapshot first.
</Note>

<span id="1-how-do-i-install-in-coexist-mode-1-install-in-coexist-mode" /><span id="2-how-do-i-import-and-stage-the-apps-2-import-and-stage" /><span id="2-import-and-stage" /><span id="3-how-do-i-verify-the-staged-apps-3-verify-the-staged-apps" /><span id="3-verify-the-staged-apps" /><span id="4-how-do-i-take-over-this-servers-ports-4-take-over-this-servers-ports" /><span id="a-container-that-is-not-a-recognised-proxy-holds-a-port" /><span id="a-host-service-nginx-apache-holds-a-port" /><span id="automatic-certificates-are-off" /><span id="certificates-are-issued-on-first-use-http-01" /><span id="from-the-api" /><span id="nginx-or-caddy-as-the-old-proxy" /><span id="read-the-plan" /><span id="read-the-preflight" /><span id="related" /><span id="systemd-holds-the-ingress-sockets" /><span id="the-old-platform-starts-its-proxy-again" /><span id="the-old-proxy-has-restart-policy-always" /><span id="the-old-proxy-serves-domains-levelrail-does-not-manage" /><span id="the-path-in-five-stages" /><span id="the-verification-window" /><span id="what-are-the-five-stages-the-path-in-five-stages" /><span id="what-can-go-wrong" /><span id="what-can-go-wrong-what-can-go-wrong" />

## Before you start
- You have root on the server, a fresh backup of every database and volume, and a quiet hour.
- Ports 8088 and 8443 are free.
- You will import with your platform's guide: [Coolify](/migrate-from-coolify), [Dokploy](/migrate-from-dokploy) or [CapRover](/migrate-from-caprover).

<span id="from-the-cli" /><span id="run-it" /><span id="what-the-run-does-exactly" />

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
Move this server from its old platform to Levelrail, which is installed in coexist mode.
Follow https://docs.levelrail.com/migrate-same-server.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with import takeover plan and explain every blocker. Never run the takeover without my yes.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Install with CLI step 1.
2. Import, stage and verify in **Settings**, then **Import from another platform**.
3. Press **Enable routing** per app.
4. Open **Migrate**, then **Take over ports**. Read the checklist and plan, and press **Re-check** after each fix.
5. Press **Take over ports**, type `takeover` and confirm. Each step is shown live.

</Tab>
<Tab title="CLI">

### 1. Install beside the old platform {#1-install-in-coexist-mode}
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh --coexist --domain apps.example.com
```
Levelrail listens on 8088 and 8443. The old platform keeps serving. See [existing proxy](/behind-an-existing-proxy).

### 2. Import and verify
Follow your platform's guide up to **Build and verify**. Each app should end `verified`. Copy databases and volumes there too.

### 3. Route and check
Enable routing for each app in the wizard's **Cutover** step, then:
```bash
levelrail-cli proxy verify
```
Each domain should answer through Levelrail. See [two copies of one domain](#two-copies-of-one-domain) if it does not.

### 4. Read the preflight {#4-take-over-this-servers-ports}
```bash
levelrail-cli import takeover plan
levelrail-cli import takeover run --dry-run
```
You see who holds ports 80 and 443, every blocker with its fix, and the steps. Nothing changes.

### 5. Take over
```bash
levelrail-cli import takeover run --confirm takeover
```
The old proxy is stopped (not removed), the control plane restarts once and checks every domain over HTTPS. Expect a short pause. If the check does not pass within 5 minutes, it rolls back by itself.

### 6. Watch
```bash
levelrail-cli import takeover status
```
You see each step and the result per domain. Keep the old platform stopped, not deleted, for a few days.

</Tab>
</Tabs>

<span id="5-how-do-i-roll-back-5-rolling-back" />

## Roll back {#5-rolling-back}
```bash
levelrail-cli import takeover rollback
```
The previous ports and TLS settings return and the old proxy container starts again. If it cannot, the run says "Needs attention" and prints the `docker start` command.

<span id="a-domain-does-not-resolve-here" />

## Two copies of one domain
An app imported from Coolify keeps its Traefik labels on the old container. Traefik can then pick the old router, so a domain looks fine but still reaches the old app. The proxy page says "the proxy answers, but not through this server's ingress". After the takeover only Levelrail answers. The preflight lists every domain claimed twice.

## What can block you
| Blocker or warning | What to do |
| --- | --- |
| nginx, Apache or another service holds a port | Stop it, then **Re-check** |
| Certificates are issued on first use | The old certificates are not reused. Upload certificates for important domains first, or use DNS-01 |
| Automatic certificates are off | Turn on ACME with a contact email |
| The old platform restarts its proxy | Stop the proxy in the old dashboard too |
| The old proxy serves domains Levelrail does not manage | Import them first, or accept that they go offline |

## Reference
[What a takeover does, settings and API](/migration-reference-hosts#port-takeover), [preview an existing Docker host](/adopt-docker-host).
