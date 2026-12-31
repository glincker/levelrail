---
title: "How to deploy a Compose app"
sidebarTitle: "Deploy a Compose app"
description: "Check a Docker Compose file, deploy it as one app with several services, and read each service's status and logs."
---

After this guide a multi-service `compose.yaml` runs on your server as one app. You check it first, deploy it, and see each service's status.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Check the file">
Keep the file as `compose.yaml` in your project folder. An unsupported key is listed as a warning, and the deploy still runs without it.
</Step>
<Step title="Deploy it">
Use the Compose deploy option from the dashboard and pick the file. The app appears with one entry for the whole stack.
</Step>
<Step title="Read the stack">
Open the app's **Services** tab. The **Compose stack** card shows each service and whether it is running.
</Step>
<Step title="Read the logs">
Open the app's logs. They merge every service, so pick one service to narrow them down.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli compose preview -f compose.yaml
levelrail-cli compose deploy shop -f compose.yaml
levelrail-cli compose status shop
levelrail-cli compose logs shop --service api -f
levelrail-cli compose redeploy shop --service api
```

`compose preview` checks the file and saves nothing. `compose deploy` creates or updates the app named `shop`. `compose status` shows each service. `compose logs --service` follows one service, and `compose redeploy --service` recreates only that service.
</Tab>
</Tabs>

## Check it worked

Run `levelrail-cli compose status shop`. Every service should show as running. Open the app's URL and confirm the front service responds.

## Frequently asked questions

### My deploy has a warning about a key. Is it a failure?

No. A key Levelrail does not support is skipped, and the warning names the service, the key and what to do instead. Fix it when you can, because the key has no effect until you do.

### How do I undo a bad deploy?

Run `levelrail-cli compose revisions shop` to list them, then `levelrail-cli compose rollback shop` to go back to the revision before the latest. Use `--revision N` to pick another.

### Does stopping the stack delete my data?

`compose down shop` removes the services and containers but keeps the volumes. Add `--volumes` only when you want the stack's named volumes deleted too.

## Related

- [Deploy a Docker app](/how-to/deploy-a-docker-app)
- [Keep files between deploys](/how-to/keep-files-between-deploys)
- [Compose apps](/compose-apps)
