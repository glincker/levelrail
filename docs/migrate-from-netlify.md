---
title: "Migrate from Netlify to Levelrail"
sidebarTitle: "Netlify"
description: "Move a Netlify site to Levelrail: read netlify.toml, deploy the built site, check redirects and headers, then switch DNS."
"og:url": "https://docs.levelrail.com/migrate-from-netlify"
---

Your static site is served by Levelrail with its redirects and headers.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** The importer reads `netlify.toml`, not your account.
</Note>

<span id="1-inventory-what-netlify-holds" /><span id="2-create-the-site" /><span id="3-map-netlifytoml" /><span id="4-settings-around-the-site" /><span id="6-domains-and-dns-cutover" /><span id="branch-deploys" /><span id="build-hooks" /><span id="checklist" /><span id="deploy-previews" /><span id="drop-deploy" /><span id="environment-variables-and-deploy-contexts" /><span id="forms" /><span id="lock-deploys" /><span id="redirects-and-headers" /><span id="scheduled-functions" /><span id="see-also" /><span id="split-testing" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have the repository, with `netlify.toml`, `_redirects` and `_headers` if you use them.
- You know your build command and publish folder.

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
Move this Netlify site to Levelrail with the domain example.com. The publish folder is ./dist.
Follow https://docs.levelrail.com/migrate-from-netlify.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with the netlify.toml reader and a deploy dry run, and list unsupported features.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="CLI">

### 1. Read netlify.toml
```bash
levelrail-cli import netlify netlify.toml
```
It prints the build command, publish folder, redirects and headers as a document. Nothing is written.

### 2. Build and dry run
```bash
npm run build
levelrail-cli deploy ./dist --static --app my-site --dry-run
```
You see the file list. Nothing is sent.

### 3. Deploy
```bash
levelrail-cli deploy ./dist --static --app my-site
```
The folder is published as it is, honoring `_redirects`, `_headers` and `404.html`. To build from git instead, see [build from git](/migration-reference-hosted#netlify).

### 4. Check the rules
```bash
levelrail-cli static-sites routes lint my-site --redirects ./dist/_redirects --headers ./dist/_headers
levelrail-cli static-sites routes test my-site /old
```
Lint reports unsupported rules. Test shows what a path does.

### 5. Add the domain
```bash
levelrail-cli domains add my-site example.com www.example.com --dns off
```
It prints the records to create. If the zone is on Netlify DNS, move the whole zone to another host first.

### 6. Switch DNS
Change the records, then:
```bash
levelrail-cli domains check my-site example.com
```
The check passes once DNS points here.

</Tab>
</Tabs>

## Roll back
Restore the old DNS records. These steps never touch the Netlify site.

<span id="5-where-netlify-is-ahead-and-what-has-no-equivalent" />

## What does not move
| Item | What to do |
| --- | --- |
| Functions, Edge Functions | Run them as [function apps](/functions) or containers |
| Forms and old submissions | Create [forms](/forms) here and export submissions yourself |
| Identity, Blobs, build plugins | Use your own service |
| Country, language, role and cookie redirect conditions | Move the logic into an app |

## FAQ
**A redirect stopped winning over a file** Add `!` to the rule, or `force: true`.

**Where are deploy previews and build hooks?** See [Netlify mapping](/migration-reference-hosted#netlify).

## Reference
[Netlify mapping](/migration-reference-hosted#netlify), [static sites](/pages), [Netlify alternative](/netlify-alternative).
