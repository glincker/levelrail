---
title: "How to deploy from Git with Levelrail"
sidebarTitle: "Deploy from Git"
description: "Connect a Git repository and branch to a Levelrail app so every push deploys. Works with GitHub, GitLab, Bitbucket, Gitea or a repository URL."
---

After this guide, each push to the branch you chose builds and deploys the app on your server.

You need an app to connect. To start from a repository with no app yet, choose **Apps**, **New app**, **Git repository** instead.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the app's Source tab">
Open the app and go to **Source**.

<Frame>
  <img src="/assets/screenshots/app-source-light.png" alt="Levelrail app Source tab with the Connect Git source panel and provider choices" className="block dark:hidden" />
  <img src="/assets/screenshots/app-source.png" alt="Levelrail app Source tab with the Connect Git source panel and provider choices" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Press Connect Git source">
Choose **Connect Git source**. An app that runs from an image keeps serving it until the first build succeeds.
</Step>
<Step title="Pick the repository and branch">
Pick a connected provider (GitHub, GitLab, Bitbucket, Gitea or Azure DevOps) or the **URL** tab for a repository address. Then pick the branch.
</Step>
<Step title="Deploy and watch the first build">
Link the repository and deploy. Follow the build on the **Deploys** tab. Push deploys need the forge to reach your server with a webhook. A connected provider registers it for you.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps create --name web --port 3000 --repo https://github.com/acme/web
levelrail-cli apps git-source set web --repo https://github.com/acme/web --branch main --deploy
levelrail-cli apps git-source get web
```

`--deploy` starts a build right away and waits for it. The same is true of `apps git-source deploy web`: it exits with the deploy result (non-zero when it failed, was blocked or timed out), and `--wait=false` returns once the build starts. With a pasted URL, add the webhook at your forge yourself, see [Git integrations](/git-integrations).
</Tab>
</Tabs>

## Frequently asked questions

### Do I need a Dockerfile?

No. Levelrail detects Node, Go, Python, Java and other stacks and builds them with Railpack. Add a `Dockerfile` when you want full control of the image.

### Can I deploy only some tags or branches?

Yes. The Source tab has tag and branch pattern settings. From the CLI, use `levelrail-cli apps git-source settings web --tag-pattern ... --branch-pattern ...`.

### Why did a push not deploy?

Check the **Recent deliveries** panel on the Source tab. It shows bad signatures and unmatched refs. See [Git integrations](/git-integrations) for the rest.

## Related

- [Git integrations](/git-integrations) covers providers, webhooks and private repositories.
- [Deploy a Docker app](/how-to/deploy-a-docker-app) if you already build your own image.
