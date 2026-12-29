---
title: "What's new in Levelrail"
sidebarTitle: "What's new"
description: "The most useful features from Levelrail 1.6.0 to 2.1.4, each with a short guide: guided setup, app moves, safer rollbacks, certificates, backups and pipelines."
"og:url": "https://docs.levelrail.com/whats-new"
---

The features from 1.6.0 to 2.1.4 that are worth trying, grouped by what you want to do. Every line links to the how-to. The full list is in the [changelog](/changelog).

## Next release

- Heartbeat monitors can accept Sentry SDK cron check-ins sent with the app's DSN key. Turn it on in the monitor form or with `--sdk-check-ins`; check-ins are ignored while it is off.

### Upgrade notes

- **Sentry cron check-ins stop until you opt in.** Existing monitors ignore SDK check-ins until `--sdk-check-ins` is set (`levelrail-cli monitors update <id> --sdk-check-ins`, or the monitor form). The server logs a warning when it ignores one.
- **Outbound requests to this server's own public IP are limited.** Monitors, backups and exports that reach this server on a port other than the ingress ports now need `APP_OUTBOUND_ALLOW_SERVER_ADDRESS=true`. See [monitors](/monitors#network-safety).
- **Apps with host mounts need the root ability to change what they run.** This includes existing scheduled deploys and auto-promotes set up by someone without it, and setting variables such as `NODE_OPTIONS` or `PATH` on a shared environment, project or organization such an app reads.
- **Pipelines with HMAC push webhooks ignore query parameters.** Put anything the pipeline needs in the signed payload.

## New in 2.1.4

<CardGroup cols={2}>
  <Card title="Cloudflare next actions" href="/hubs/cloudflare-r2">
    The Cloudflare hub shows what to do next, maps app domains and checks hostnames. R2 buckets become storage destinations.
  </Card>
  <Card title="Backup storage forecast" href="/backups">
    See how fast a backup target grows and its estimated monthly price.
  </Card>
  <Card title="Database index changes" href="/managing-databases">
    Drop an index, add a constraint, review earlier changes and undo one by its id.
  </Card>
  <Card title="Check your coding agents" href="/coding-agents">
    One command finds missing MCP connections and stale skills, and prints the next step.
  </Card>
</CardGroup>

### Try it

```bash
# Save an R2 bucket as a storage destination: preview it first
levelrail-cli cloudflare r2 use-for-storage my-bucket --name r2-backups --dry-run

# Forecast growth and price for a backup target
levelrail-cli backup-targets forecast <target-id>

# List earlier index changes on a database
levelrail-cli databases index-fix my-db

# Check the agents on this computer
levelrail-cli agents doctor
```

Success looks like this: the first command shows its plan without saving anything, the forecast prints current size and price (growth appears after a week of samples), `index-fix` lists past changes, and `agents doctor` prints a next command for anything that needs attention.

Next: [prove your backups work](/prove-your-backups-work), then [connect an AI agent](/mcp).

## New in 2.0.0

<CardGroup cols={2}>
  <Card title="Guided first run" href="/first-15-minutes">
    Full screen setup checks your server, with optional sign-in, email and backup steps.
  </Card>
  <Card title="Canvas mode (beta)" href="/canvas-mode">
    A project wall, a live project map and an editor where you plan before you save. Off until you turn it on.
  </Card>
  <Card title="Move apps between servers" href="/node-placement-and-moves">
    Move apps, databases and whole projects with a preview, progress and rollback.
  </Card>
  <Card title="Safer rollbacks" href="/deploying-apps-deploy-and-roll-back">
    Roll back with a preview, or in one click after a failed deploy.
  </Card>
  <Card title="Fix a domain" href="/domain-diagnosis">
    See the next step for each domain, retry a certificate and renew it in place.
  </Card>
  <Card title="Cloudflare Tunnel setup" href="/cloudflare-tunnel">
    A setup guide, a one click hub tunnel and route health.
  </Card>
  <Card title="Add servers" href="/multi-cloud-provisioning">
    A guided wizard, plus Linode servers from the dashboard, API and CLI.
  </Card>
  <Card title="Run on a NAS" href="/synology">
    Run the full server on a NAS, with a homelab view and a Synology guide.
  </Card>
  <Card title="Adopt running stacks" href="/adopt-docker-host">
    See stacks run by other tools as external apps, without copying or restarting them.
  </Card>
  <Card title="Preview settings" href="/preview-environments">
    Idle previews expire with notice. Trigger, cap and size are live settings.
  </Card>
</CardGroup>

### Before you upgrade to 2.0.0

- Previews and branch deploys are now password protected by default.
- If you installed with Docker Compose, replace your `docker-compose.yml`. The new file uses host networking.

Follow the [2.0 upgrade guide](/upgrade-to-2-0).

## New in 1.8.0

<CardGroup cols={2}>
  <Card title="Your own certificates" href="/domain-certificates">
    Upload certificates, with versions, rollback and expiry alerts, in one certificate hub.
  </Card>
  <Card title="Pipeline designer" href="/pipelines">
    Edit a pipeline visually and keep your YAML and its comments.
  </Card>
  <Card title="Files in a running container" href="/app-files">
    Edit, upload and delete files from the dashboard, CLI and API.
  </Card>
  <Card title="Import a compose file" href="/migrate-from-docker-compose">
    A dry run explains what cannot be mapped, and database services become managed databases.
  </Card>
</CardGroup>

## New in 1.7

<CardGroup cols={2}>
  <Card title="Incremental backups" href="/backups">
    Encrypted incremental volume backups, with a NAS share as a destination.
  </Card>
  <Card title="Sign-in in front of an app" href="/domain-edge-controls#built-in-sign-in-sso-for-apps">
    Put a sign-in in front of any app.
  </Card>
  <Card title="Find the bad release" href="/find-bad-release">
    A guided bisect finds the release that broke an app.
  </Card>
  <Card title="Time travel" href="/time-travel">
    Compare an app with an earlier point and revert with a guard.
  </Card>
  <Card title="Cloudflare and other hubs" href="/hubs">
    Manage provider accounts, DNS and certificates from the dashboard.
  </Card>
  <Card title="Usage modes" href="/usage-modes">
    Choose how you use Levelrail and the sidebar and templates follow.
  </Card>
</CardGroup>

## New in 1.6.3

<CardGroup cols={2}>
  <Card title="Request inspector" href="/request-inspector">
    Inspect the requests an app receives.
  </Card>
  <Card title="Readable browser errors" href="/error-tracking">
    Source maps turn browser stack traces into readable ones.
  </Card>
</CardGroup>

## New in 1.6.2

<CardGroup cols={2}>
  <Card title="Sleep when idle" href="/sleep-when-idle">
    See what is asleep, how fast it wakes and what it saves, and get alerted if a wake fails.
  </Card>
  <Card title="Cloudflare Tunnel" href="/cloudflare-tunnel">
    Publish with no open inbound port: paste a tunnel token, then watch status and logs.
  </Card>
</CardGroup>

## New in 1.6.1

<CardGroup cols={2}>
  <Card title="Check a server rebuild first" href="/disaster-recovery">
    A read only restore preflight for rebuilding a lost server.
  </Card>
  <Card title="Uptime checks from several places" href="/monitors">
    Run monitors from other nodes and require a location quorum.
  </Card>
  <Card title="Catch risky migrations" href="/migration-safety-check">
    Get warned about database migrations that lock tables or destroy data.
  </Card>
  <Card title="Who ships this package?" href="/supply-chain#who-ships-this-package">
    Find every running app that ships a package or advisory.
  </Card>
  <Card title="Secrets in logs" href="/environment-and-secrets#secrets-seen-in-logs">
    Get an alert when an app prints one of its own secrets.
  </Card>
  <Card title="Network blips retry themselves" href="/deploy-failures#automatic-retry">
    Deploys that fail on a network error are retried.
  </Card>
  <Card title="Rollback images stay" href="/deploy-safety#rollback-images-and-outside-cleanups">
    Keep rollback images even if something else cleans up Docker.
  </Card>
  <Card title="One disk budget" href="/low-scale#one-disk-budget-for-telemetry">
    Cap metrics, logs and traces together on a small server.
  </Card>
  <Card title="AI agent sign-in" href="/ai-control#how-does-an-ai-agent-sign-in-as-itself">
    Let an agent request its own identity, and approve it.
  </Card>
  <Card title="One replica per node" href="/app-spec-reference#workload">
    Run a service on every eligible node with `workload: per-node`.
  </Card>
  <Card title="Step by step canaries" href="/rollout-control#canary-step-plan">
    Hold at each step and advance by hand.
  </Card>
</CardGroup>

## New in 1.6.0

<CardGroup cols={2}>
  <Card title="Pipeline services and shards" href="/pipelines#service-containers">
    Databases next to a job, [parallel shards](/pipelines#parallel-shards) and tests split by past timing.
  </Card>
  <Card title="Run a job on your machine" href="/pipelines#run-a-job-on-your-machine">
    Try a pipeline job locally before you push.
  </Card>
  <Card title="Recovery readiness" href="/database-backup-and-restore#check-recovery-readiness">
    See what you could restore today, and apply a protect plan.
  </Card>
  <Card title="Sleep idle databases" href="/database-settings#put-an-idle-database-to-sleep">
    By hand or on a schedule.
  </Card>
  <Card title="Alert routing" href="/alert-rules-and-channels#route-alerts-to-the-right-channel">
    Send each alert to the right channel, with links to logs and deploys.
  </Card>
  <Card title="Incidents" href="/monitors#internal-incidents">
    Track an incident internally and publish it when you are ready.
  </Card>
  <Card title="Tracing with one switch" href="/tracing#turn-it-on-with-one-switch">
    Turn tracing on for an app and watch spans arrive.
  </Card>
  <Card title="Deployments in one place" href="/deployment-hub">
    The deployment hub, plus [delivery metrics](/metrics-reference#delivery-metrics).
  </Card>
  <Card title="Service map and updates" href="/service-map">
    See how services connect, and what needs updating in the [update center](/update-center).
  </Card>
  <Card title="Adopt a Docker host" href="/adopt-docker-host">
    Bring containers you already run under Levelrail.
  </Card>
  <Card title="Desktop app" href="/desktop-app">
    Run and manage Levelrail in a local virtual machine.
  </Card>
</CardGroup>
