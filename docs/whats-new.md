---
title: "What's new in Levelrail"
sidebarTitle: "What's new"
description: "The most useful features from Levelrail 1.6.0 to 1.6.2, each with a short guide: pipelines, recovery, alerts, deploy safety and AI agent sign-in."
"og:url": "https://docs.levelrail.com/whats-new"
---

The features from 1.6.2, 1.6.1 and 1.6.0 that are worth trying, grouped by what you want to do. Every line links to the how-to. The full list is in the [changelog](/changelog).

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
  <Card title="Desktop runtime on Mac" href="/desktop-runtime">
    Run and manage Levelrail in a local virtual machine.
  </Card>
</CardGroup>
