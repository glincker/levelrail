---
title: "How-to guides"
description: "Step-by-step guides with screenshots for common Levelrail tasks: deploy, domains, secrets, logs, backups, rollbacks, alerts and more."
---

Each guide covers one task with the dashboard steps and the matching CLI commands. Start with the task you need.

You need a [running Levelrail server](/getting-started) and a dashboard sign-in. For the CLI tabs, [install `levelrail-cli`](/install-the-cli) and sign in once with `levelrail-cli login --device --api-url https://console.example.com`, using your own dashboard address. The examples use an app named `web`.

<CardGroup cols={2}>
  <Card title="Deploy a Docker app" href="/how-to/deploy-a-docker-app">
    Run a Docker image on your server with a port and a readiness check.
  </Card>
  <Card title="Deploy from Git" href="/how-to/deploy-from-git">
    Connect a repository and branch so every push deploys.
  </Card>
  <Card title="Add a domain with HTTPS" href="/how-to/add-a-domain-with-https">
    Point a domain at your server and get a certificate.
  </Card>
  <Card title="Set environment variables and secrets" href="/how-to/set-environment-variables-and-secrets">
    Store plain values and encrypted secrets per app.
  </Card>
  <Card title="View logs" href="/how-to/view-logs">
    Search and tail an app's logs in the dashboard or the CLI.
  </Card>
  <Card title="Back up a database" href="/how-to/back-up-a-database">
    Take a backup to your backup target and verify it.
  </Card>
  <Card title="Roll back a deploy" href="/how-to/roll-back-a-deploy">
    Put an earlier working release live again.
  </Card>
  <Card title="Set up alerts" href="/how-to/set-up-alerts">
    Connect a channel and get notified when an app misbehaves.
  </Card>
  <Card title="Publish a status page" href="/how-to/publish-a-status-page">
    Show service health and post incidents to visitors.
  </Card>
  <Card title="Add another server" href="/how-to/add-another-server">
    Enroll a second node and run apps on it.
  </Card>
  <Card title="Install a one-click template" href="/how-to/install-a-one-click-template">
    Deploy a database, cache or app from the template catalog.
  </Card>
  <Card title="Let an app sleep when idle" href="/how-to/let-an-app-sleep-when-idle">
    Stop an idle app to free memory and CPU, and wake it on the next request.
  </Card>
</CardGroup>
