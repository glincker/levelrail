---
title: "How to roll back a deploy in Levelrail"
sidebarTitle: "Roll back a deploy"
description: "Put an earlier working release of a Levelrail app live again. Roll back from the deploy history in the dashboard or with one CLI command."
---

After this guide the app runs an earlier release that worked. Rolling back to a recorded deploy brings back its image, environment variables, health checks, replicas and resources. Secrets, domains and volumes stay as they are now.

You need at least two successful deploys of the app.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the deploy history">
Open the app and go to **Deploys**. Each history row shows the status, the commit and the time.

<Frame>
  <img src="/assets/screenshots/deploy-history-light.png" alt="Levelrail app Deploys tab with the history of deploys, authors and commits" className="block dark:hidden" />
  <img src="/assets/screenshots/deploy-history.png" alt="Levelrail app Deploys tab with the history of deploys, authors and commits" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Choose the release to return to">
Open **Deployments** in the sidebar, open the last deploy of your app that worked, and choose **Roll back to this**.

<Frame>
  <img src="/assets/screenshots/deployments-all-light.png" alt="Levelrail Deployments page listing deploys across apps, including manual rollbacks" className="block dark:hidden" />
  <img src="/assets/screenshots/deployments-all.png" alt="Levelrail Deployments page listing deploys across apps, including manual rollbacks" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Confirm and check the app">
Confirm if Levelrail asks. When the rollback finishes, open the app and confirm it is healthy.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps deploys list web
levelrail-cli apps deploys rollback-to web DEPLOY_ID
levelrail-cli apps rollback web
```

Use one of the last two commands. `rollback-to` restores a chosen deploy by its id. `apps rollback web` goes to the previous successful image, and `--image IMAGE:OLDER_TAG` picks one you name. These two change the image only.
</Tab>
</Tabs>

## Frequently asked questions

### Does a rollback restore my database?

No. Database data and volumes are not touched. Restore data with [Database backup and restore](/database-backup-and-restore).

### I changed an environment variable, not the image. Can I undo that?

Yes. Use `levelrail-cli apps changes web` to list configuration revisions, then `levelrail-cli apps revert web --to N`. Secret values are not restored from history.

### Can I undo a rollback?

Yes. Run `rollback-to` with the id of the newer deploy.

## Related

- [Rollback](/rollback) lists every way to return to a working state.
- [Deploying apps](/deploying-apps) covers deploys, promotion and rollouts.
