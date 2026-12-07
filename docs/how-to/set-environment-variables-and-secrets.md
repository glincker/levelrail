---
title: "How to set environment variables and secrets in Levelrail"
sidebarTitle: "Set variables and secrets"
description: "Set plain environment variables and encrypted secrets for a Levelrail app, apply the change and restart. Dashboard steps and CLI commands included."
---

After this guide your app reads its plain variables and encrypted secrets at start. Secret values stay masked afterwards.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the Environment tab">
Open the app and choose the **Environment** tab. Every variable the app reads is in one table with a key, a value, a type and a scope.

<Frame>
  <img src="/assets/screenshots/app-environment-light.png" alt="Levelrail app Environment tab with the variables table" className="block dark:hidden" />
  <img src="/assets/screenshots/app-environment.png" alt="Levelrail app Environment tab with the variables table" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Add the variable as plain or secret">
Choose **Add variable**. A name that looks sensitive, such as `API_KEY`, suggests **Type: Secret**. Secrets are encrypted at rest and masked in the table.
</Step>
<Step title="Review and save">
Choose **Review changes** to see added, changed and removed keys. Sensitive values stay hidden. Then save.
</Step>
<Step title="Restart to apply">
After a save, a **Redeploy needed** banner offers a restart. Running containers keep their old values until then.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli env set web LOG_LEVEL=info
levelrail-cli apps secrets set web --env-file secrets.txt
levelrail-cli apps secrets list web
levelrail-cli apps apply web
```

`secrets.txt` is a file you create first.

`secrets list` shows keys and locked state, never values. `apps apply` applies pending env and secret changes in one step. `--env-file` takes one `KEY=VALUE` secret per line.
</Tab>
</Tabs>

## Frequently asked questions

### Can I read a secret value later?

In the dashboard, choose **Reveal** and confirm it is you. From the CLI, `levelrail-cli apps env get web API_KEY --reveal` asks for your password. It also needs a token with `read:sensitive` and `secrets:reveal`, and `APP_SECRET_REVEAL_TOKENS=on` on the server.

### Can I load a whole file of variables?

Yes. Use `levelrail-cli apps env import web --file .env`, or `levelrail-cli env push web` to send your local `.env`. Add `--dry-run` first to see the change.

### Why is my new secret not in the running app?

Changes apply on the next restart or deploy. Run `levelrail-cli apps apply web`, or use the restart from the banner.

## Related

- [Environment variables and secrets](/environment-and-secrets) covers scopes, vault references and the secret rules.
- [Environment contract](/env-contract) describes the variables an app declares.
