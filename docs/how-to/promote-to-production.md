---
title: "How to promote to production in Levelrail"
sidebarTitle: "Promote to production"
description: "Move the image that runs on staging to production without rebuilding it, check the preview, and roll back from the dashboard or the CLI."
---

After this guide production runs the same image you tested on staging, and you know how to go back.

You need two apps in the same project, in different environments. The examples use `web-staging` and `web-prod`. Staging must be healthy.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Start the promotion">
Open `web-staging`, go to **Deploys** and choose **Promote**. Pick the production environment.
</Step>
<Step title="Read the preview">
Check the image on each side and the environment variable keys that would change. Secret values, domains, ports and volumes stay those of the production app.
</Step>
<Step title="Confirm">
Confirm the promotion. If production is protected, it waits until a different person approves it.
</Step>
<Step title="Roll back if needed">
Open **Deployments** in the sidebar, open the last deploy of `web-prod` that worked, and choose **Roll back to this**.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
The built-in production environment ID is `env_production` (for a project's own environments, run `levelrail-cli apps environments list <project-id>`). Preview, then promote:

```bash
levelrail-cli apps promote web-staging --to env_production --preview
levelrail-cli apps promote web-staging --to env_production --target web-prod --confirm --wait
```

`--confirm` is needed for a protected environment and creates a pending approval that a different person approves.

To roll back, return to the previous successful deploy or pick one:

```bash
levelrail-cli apps rollback web-prod --wait
levelrail-cli apps deploys list web-prod
levelrail-cli apps deploys rollback-to web-prod DEPLOY_ID
```
</Tab>
</Tabs>

## Frequently asked questions

### Does a promotion rebuild the image?

No. It ships the image that staging runs.

### Are environment variables copied?

Not by default. Add `--include-env` to apply added and removed plain keys. Secret values are never copied.

## Related

- [Promotions and release notes](/promotions-and-releases)
- [Environments](/environments)
- [Roll back a deploy](/how-to/roll-back-a-deploy)
