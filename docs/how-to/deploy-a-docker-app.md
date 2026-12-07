---
title: "How to deploy a Docker app with Levelrail"
sidebarTitle: "Deploy a Docker app"
description: "Deploy any Docker image to your own server with Levelrail. Set the image and port, wait for the health check, then open the running app."
---

After this guide a Docker image runs on your server as a healthy app, and its overview page shows the status and address.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the new app form">
Go to **Apps**, choose **New app**, then pick **Container image**.

<Frame>
  <img src="/assets/screenshots/new-app-wizard-light.png" alt="Levelrail New app page with source cards including Container image" className="block dark:hidden" />
  <img src="/assets/screenshots/new-app-wizard.png" alt="Levelrail New app page with source cards including Container image" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Paste the image and preview">
Paste the image and tag, for example `nginx:1.27-alpine`, into the **Import anything** box and choose **Preview plan**. In the plan, check the **App name** and set the **Container port**, for example `80`.
</Step>
<Step title="Deploy and wait for it to be healthy">
Choose **Deploy**. Levelrail pulls the image, starts the container and waits for it to pass its readiness check. The app overview then shows its status and address.

<Frame>
  <img src="/assets/screenshots/app-overview-light.png" alt="Levelrail app overview showing a healthy app and its address" className="block dark:hidden" />
  <img src="/assets/screenshots/app-overview.png" alt="Levelrail app overview showing a healthy app and its address" className="hidden dark:block" />
</Frame>
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps create --name web --image nginx:1.27-alpine --port 80
levelrail-cli apps wait web
levelrail-cli apps status web
```

`apps create` with `--image` skips the build step. Add `--replicas 2` or `--strategy rolling|recreate|blue-green` when you need them.
</Tab>
</Tabs>

## Frequently asked questions

### Which image tag should I use?

Pin a specific tag such as `nginx:1.27-alpine`. A pinned tag means a redeploy pulls the image you tested, and a rollback can return to an exact earlier image.

### Can the image come from a private registry?

Yes. Add a registry credential in **Settings, Registry credentials** first, then use the full image reference. Public images need none.

### How do I change the image later?

Run `levelrail-cli apps deploy web --image IMAGE:NEW_TAG`. See [Deploying apps](/deploying-apps) for the other deploy paths.

## Related

- [Deploying apps](/deploying-apps) has the full reference for images, strategies and rollouts.
- [Deploy from Git](/how-to/deploy-from-git) builds your code on every push instead.
