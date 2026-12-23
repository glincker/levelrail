---
title: "Tutorials"
description: Step-by-step tutorials for self-hosting with Levelrail, from Docker deploys and Postgres to S3 backups, GitHub Actions, and built-in logs and metrics.
"og:url": "https://docs.levelrail.com/tutorials"
---

Each tutorial is a complete walkthrough you can finish in 10 to 15 minutes on your own server. The commands and sample output come from a real instance, so IDs, timestamps, and digests will differ on yours. If something does not match what you see, [open an issue](https://github.com/glincker/levelrail/issues).

New here? Install Levelrail with [Getting started](/getting-started) first, then pick any tutorial below. They build on each other lightly, but each one stands alone.

## Deploy and ship

<CardGroup cols={2}>

<Card title="Deploy a Docker app with a custom domain and instant rollback" href="/tutorials/deploy-a-docker-app">

Run any image on your own server, put it on a domain, ship a second version, and roll back with one command.

</Card>
<Card title="Zero-downtime deploys with health checks" href="/tutorials/zero-downtime-deploys-with-health-checks">

Make a bad release fail before it replaces a good one, read the structured failure, and recover.

</Card>
<Card title="Deploy from GitHub Actions" href="/tutorials/deploy-from-github-actions">

Build in CI, deploy to your own server on every push, and fail the pipeline if the rollout fails.

</Card>
<Card title="Deploy a Next.js app to your own server" href="/tutorials/deploy-nextjs">

Deploy from a git repository with the right port, a health check, a domain and a one-command rollback.

</Card>
</CardGroup>

## Data and backups

<CardGroup cols={2}>

<Card title="Connect an app to a managed Postgres database" href="/tutorials/connect-an-app-to-postgres">

Create the database, connect it with one command, and confirm the connection string reaches your app.

</Card>
<Card title="Back up Postgres to S3 and test the restore" href="/tutorials/back-up-postgres-to-s3">

Schedule backups to S3, R2, or any S3-compatible bucket, verify them, and restore over the original or into a new copy.

</Card>
<Card title="Back up to Cloudflare R2 with one command" href="/tutorials/back-up-to-cloudflare-r2">

Create an R2 bucket and a bucket scoped backup target from the Cloudflare hub, then run a first backup.

</Card>
<Card title="Rehearse a control plane restore" href="/tutorials/rehearse-a-control-plane-restore">

Dry run a snapshot against the live instance, restore it into a scratch directory and boot a second copy to prove it.

</Card>
<Card title="Recover an app after losing its volume" href="/tutorials/recover-an-app-after-losing-its-volume">

Back up an app volume, destroy it, restore it and compare a marker file, with the measured time of each step.

</Card>
<Card title="Survive a node loss" href="/tutorials/survive-a-node-loss">

Join a worker, stop it on purpose, read the failure plan and timeline, then bring it back, with measured timings.

</Card>
<Card title="Run one app across two clouds" href="/tutorials/one-app-across-two-clouds">

Two copies on two providers and CPU types, one database, and what happens when an agent stops.

</Card>
</CardGroup>

## Self-host an app

<CardGroup cols={2}>

<Card title="Self-host Vaultwarden (Bitwarden-compatible)" href="/tutorials/self-host-vaultwarden">

Deploy from the [template catalog](/templates-and-registry), add a domain, and back up the data volume.

</Card>
</CardGroup>

## Operate

<CardGroup cols={2}>

<Card title="Debug an app with built-in logs and metrics" href="/tutorials/debug-an-app-with-logs-and-metrics">

Search logs, follow them live, read CPU and memory, and start from the health score. No Grafana to install.

</Card>
</CardGroup>

## Watch and recover

<CardGroup cols={2}>

<Card title="Get a ping when your Levelrail server stops" href="/tutorials/heartbeat-ping-out">

Point the off-host heartbeat at a monitor you control, so a dead server still raises an alert.

</Card>
<Card title="Send a crashloop alert to ntfy" href="/tutorials/alerts-to-ntfy">

Connect an ntfy topic as a channel, alert when an app restarts in a loop, and check the delivery history.

</Card>
</CardGroup>

## Reach and secure

<CardGroup cols={2}>

<Card title="Get a certificate behind CGNAT with DNS-01" href="/tutorials/dns-01-behind-cgnat">

Issue trusted certificates for a home server with no inbound port, using DNS-01 and dynamic DNS, and learn what is still needed for public access.

</Card>
<Card title="Put an app behind Cloudflare Tunnel and Access" href="/tutorials/cloudflare-protect-an-app">

Plan, apply and roll back a tunnel plus a sign-in requirement for one app.

</Card>
<Card title="Export and import DNS records with the Cloudflare hub" href="/tutorials/import-dns-records-from-cloudflare">

Export a zone, preview an import with a dry run, and change records safely.

</Card>
</CardGroup>

## Looking for something else?

The how-to guides cover one task each in more depth, and the [CLI reference](/cli-reference) lists every command. To compare Levelrail with other self-hosted platforms, see the [comparison](/comparison).
