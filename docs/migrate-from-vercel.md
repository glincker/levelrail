---
title: "Migrate from Vercel to Levelrail"
sidebarTitle: "Vercel"
description: "Move one Vercel project to Levelrail with a dry run, deploy it from your folder, check it, then switch DNS yourself. Vercel is left untouched."
"og:url": "https://docs.levelrail.com/migrate-from-vercel"
---

One Vercel project runs on Levelrail under its own domain.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="1-inventory-what-vercel-holds" /><span id="2-map-vercel-concepts-to-levelrail" /><span id="3-procedure" /><span id="cron-recipe-with-a-bearer-header" /><span id="cut-over-dns" /><span id="export-checklist-before-a-plan-change-or-shutdown" /><span id="my-redirects-or-headers-did-not-carry-over" /><span id="not-translated" /><span id="see-also" /><span id="verify" /><span id="what-moves" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have the project folder with `vercel.json` or `package.json`.
- You pulled Production variables with `vercel env pull .env.production.local --environment production`. Sensitive ones are not included.

<span id="6-shadow-run-checklist" /><span id="dry-run" /><span id="run-it" /><span id="steps" /><span id="the-seven-printed-steps" />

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
Move this Vercel project to Levelrail with the domain example.com. Variables are in ./.env.production.local, do not print that file.
Follow https://docs.levelrail.com/migrate-from-vercel.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --dry-run only and list what is not carried over.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="CLI">

### 1. Dry run
```bash
levelrail-cli import vercel . --name my-site --env-file .env.production.local --domain example.com --dry-run
```
You see seven numbered steps. Nothing is created and no DNS changes.

### 2. Run it
```bash
levelrail-cli import vercel . --name my-site --env-file .env.production.local --domain example.com
```
It asks before the deploy and the domain steps. The folder is built, `example.com` and `www` are attached, and each cron becomes a job.

### 3. Add sensitive values
```bash
levelrail-cli apps secrets set my-site --env-file secrets.env --apply
```
The app restarts with them. Delete both env files.

### 4. Check before DNS
```bash
levelrail-cli apps status my-site
curl --resolve example.com:443:SERVER_IP -k https://example.com/
```
The app is running and answers with your page. `-k` is for the self-signed certificate before DNS points here.

### 5. Switch DNS
Lower the TTL a day ahead, then set the records the command printed at your DNS host.
```bash
levelrail-cli domains check my-site example.com
```
The check passes once DNS points here.

### 6. Watch it
```bash
levelrail-cli apps logs my-site --follow
```
Run both side by side: keep the Vercel project until you have seen a full traffic cycle, including cron jobs.

</Tab>
</Tabs>

<span id="5-dns-cutover-and-rollback-plan" /><span id="roll-back-if-needed" />

## Roll back
Restore the old DNS records. Vercel is never changed. For a bad release here, run `levelrail-cli apps deploys list my-site`, then `levelrail-cli apps deploys rollback-to my-site DEPLOY_ID`.

<span id="4-what-has-no-equivalent" /><span id="build-time-versus-runtime-env" /><span id="environment-variables-from-vercel-env-pull" /><span id="the-command-refuses-my-env-file" />

## What does not move
| Item | What to do |
| --- | --- |
| Edge Middleware and edge runtime | Move that code to the Node runtime |
| Vercel Postgres, KV, Blob | Create a [managed database](/managing-databases) and copy data |
| Redirects and headers outside Next.js, `has` and `missing` rewrites | The command lists each one, recreate it |
| Preview deployments | Enable [previews](/preview-environments) per app |

## FAQ
**The command refuses my env file** A name that looks like a secret store needs `--allow-secret-path`.

**Next.js build values are wrong** `NEXT_PUBLIC_` values are read at build time, see [Next.js notes](/migration-reference-hosted#build-time-versus-runtime-env).

**Can it read my Vercel account?** `levelrail-cli import platform vercel --dry-run` does, with a token, see [mapping](/migration-reference-hosted#vercel).

## Reference
[Vercel mapping and Next.js notes](/migration-reference-hosted#vercel), [Vercel alternative](/vercel-alternative).
