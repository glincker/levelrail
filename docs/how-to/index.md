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
  <Card title="Run a scheduled job" href="/how-to/run-a-scheduled-job">
    Preview cron run times, create a recurring job and read its history.
  </Card>
  <Card title="Monitor a website" href="/how-to/monitor-a-website">
    Check a site on an interval and send down alerts to a channel.
  </Card>
  <Card title="Add a teammate with limited access" href="/how-to/add-a-teammate-with-limited-access">
    Invite someone with a role preset or chosen abilities, then change or remove it.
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
  <Card title="Fix a failed deploy" href="/how-to/fix-a-failed-deploy">
    Read the failure code and suggested fix, then retry when it makes sense.
  </Card>
  <Card title="Free up disk space" href="/how-to/free-up-disk-space">
    Find what fills the disk, preview a cleanup, then run it.
  </Card>
  <Card title="Upgrade safely" href="/how-to/upgrade-safely">
    Preview an upgrade, take a backup, apply it and check the result.
  </Card>
  <Card title="Sign in when locked out" href="/how-to/sign-in-when-locked-out">
    Use the recovery path that still works and check your recovery paths.
  </Card>
  <Card title="Restore a database" href="/how-to/restore-a-database">
    Restore a backup as a new database, or in place when you accept the overwrite.
  </Card>
  <Card title="Use a private registry" href="/how-to/use-a-private-registry">
    Save a login for a private image registry and attach it to an app.
  </Card>
  <Card title="Preview each pull request" href="/how-to/preview-each-pull-request">
    Turn on previews, find the URL for a pull request, and clean it up.
  </Card>
  <Card title="Deploy a Compose app" href="/how-to/deploy-a-compose-app">
    Check a compose file, deploy it as one app and read each service.
  </Card>
  <Card title="Keep files between deploys" href="/how-to/keep-files-between-deploys">
    Add a named volume, redeploy, and back the volume up.
  </Card>
  <Card title="App shows 502" href="/how-to/app-shows-502">
    Check the app is running, listening on the right port and passing its health check.
  </Card>
  <Card title="Fix a certificate" href="/how-to/fix-a-certificate">
    Check DNS, ports, a proxy in front and the rate limit, then retry the request.
  </Card>
  <Card title="Move to a new server" href="/how-to/move-to-a-new-server">
    Copy databases and volumes to a bigger server, verify them, then cut over.
  </Card>
  <Card title="Connect to a database from your laptop" href="/how-to/connect-to-a-database-from-your-laptop">
    Open a private tunnel and use psql.
  </Card>
  <Card title="Deploy from CI" href="/how-to/deploy-from-ci">
    Deploy from GitHub Actions with a least-privilege token.
  </Card>
  <Card title="Promote to production" href="/how-to/promote-to-production">
    Ship the image from staging and roll back.
  </Card>
</CardGroup>
