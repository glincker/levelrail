---
title: "Migrate from Cloud Run to Levelrail"
sidebarTitle: "Cloud Run"
description: "Move a Cloud Run service to Levelrail: export its YAML, run the same image, copy secrets and Cloud SQL data, then switch DNS."
"og:url": "https://docs.levelrail.com/migrate-from-cloud-run"
---

The same container image runs on your own server.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="1-inventory-what-cloud-run-holds" /><span id="3-deploy-the-same-container-image" /><span id="6-domains-jobs-logs-and-metrics" /><span id="8-what-you-give-up" /><span id="domains-and-certificates" /><span id="image-not-reachable-from-your-server" /><span id="logs-and-metrics" /><span id="private-image-in-artifact-registry" /><span id="public-image" /><span id="scheduled-jobs" /><span id="see-also" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have `gcloud` access to the project.
- The server can pull the image, or you add a [registry credential](/migration-reference-hosted#cloud-run).

<span id="2-map-cloud-run-concepts-to-levelrail" /><span id="7-cutover-and-shadow-run" />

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
Move the Cloud Run service web in region us-central1 to Levelrail.
Follow https://docs.levelrail.com/migrate-from-cloud-run.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start by exporting and reading the service YAML, and list what needs manual work. Never print secret values.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="CLI">

### 1. Export and read the service
```bash
gcloud run services describe web --region us-central1 --format export > service.yaml
levelrail-cli import cloud-run service.yaml
```
You see image, port, env names, resources and minimum scale. Secrets are listed by name only.

### 2. Run the same image
```bash
levelrail-cli apps create --name web --image us-central1-docker.pkg.dev/PROJECT/REPO/web:1.4.2 --port 8080
```
The app is created and pulls the image.

### 3. Set env and secrets
Put plain values (include `PORT=8080`) in `prod.env` and secret values in `secrets.env`.
```bash
levelrail-cli apps env import web --file prod.env
levelrail-cli apps secrets set web --env-file secrets.env --apply
```
The app restarts with them. Delete both files.

### 4. Move Cloud SQL data
Run the Cloud SQL Auth Proxy and stop writes first.
```bash
levelrail-cli databases create --name main-db --engine postgres --version 16
pg_dump --format=custom --no-owner --no-acl --host=127.0.0.1 --username=app --dbname=appdb --file=appdb.dump
levelrail-cli databases import main-db --in appdb.dump
levelrail-cli databases link main-db web
levelrail-cli apps apply web
```
The app restarts on the new database. Delete `appdb.dump`.

### 5. Test before DNS
```bash
levelrail-cli domains add web app.example.com --dns off
curl --resolve app.example.com:443:SERVER_IP -k https://app.example.com/
```
You get your app's response from the new server.

### 6. Switch DNS
Lower the TTL a day ahead, change the records, then:
```bash
levelrail-cli domains check web app.example.com
```
The check passes once DNS points here.

</Tab>
</Tabs>

<span id="redeploy-and-roll-back" />

## Roll back
Restore the old DNS records and domain mapping. These steps never change Cloud Run. For a bad release here, use `levelrail-cli apps deploys rollback-to web DEPLOY_ID`.

<span id="4-env-vars-secrets-health-checks" /><span id="5-move-cloud-sql-data" />

## What does not move
| Item | What to do |
| --- | --- |
| Request based autoscaling | Set a replica count, or see [autoscaling](/autoscaling) |
| Service account access to Google APIs | Store a key as a secret |
| Cloud Scheduler and Cloud Run Jobs | Recreate as [scheduled jobs](/scheduled-jobs) |
| Secret files and live Secret Manager links | Read the value from an env var |

## FAQ
**The image is private** Create a [registry credential](/migration-reference-hosted#cloud-run) first.

**Is it cheaper?** It depends on traffic, see [Cloud Run alternative](/cloud-run-alternative).

## Reference
[Cloud Run mapping](/migration-reference-hosted#cloud-run), [domains](/domains-and-ingress).
