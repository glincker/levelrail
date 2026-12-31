---
title: "Deploying and managing apps"
sidebarTitle: "Deploying apps"
description: Create, deploy, roll back, configure, promote, and operate an app on Levelrail, from the dashboard, CLI, or API.
"og:url": "https://docs.levelrail.com/deploying-apps"
---

An app is a container (or a set of them) that Levelrail keeps running for you. You describe it once, from the dashboard, the CLI, or an `app.yaml` in your repo. Levelrail builds it if needed, starts it, waits until it is healthy, switches traffic to it, and keeps every previous image so you can go back. This page is the overview. Each task has its own page, linked below.

<img src="/assets/screenshots/app-overview-page-light.png" alt="Levelrail app overview page with health status, setup checklist, and recent activity" className="block dark:hidden" />
<img src="/assets/screenshots/app-overview-page.png" alt="Levelrail app overview page with health status, setup checklist, and recent activity" className="hidden dark:block" />

## Prerequisites

- A Levelrail control plane you can sign in to, with the `levelrail-cli auth login` session set up.
- An app source: a Docker image, a git repository, a Docker Compose file, or an `app.yaml`.
- The `deploy` ability for deploys and the `write` ability for creating or editing an app. See [Identity and access](/identity-and-access).

## Pick a deploy path

| If you have | Use | Guide |
| --- | --- | --- |
| A Docker image already built and pushed to a registry | `levelrail-cli apps create --name NAME --image IMAGE --port PORT` | [Create an app](/deploying-apps-create) |
| A git repository | Build from source with BuildKit (Dockerfile) or Railpack (no Dockerfile) | [Create an app](/deploying-apps-create) |
| A Docker Compose file | `levelrail-cli apps deploy-compose NAME --file compose.yaml` | [Create an app](/deploying-apps-create) |
| A multi-service `app.yaml` | `levelrail-cli apps deploy-spec NAME --file app.yaml` | [Create an app](/deploying-apps-create) |
| Nothing yet, and you want a starting point | `levelrail-cli init --template web-service` | [Create an app](/deploying-apps-create) |
| A local directory with no git remote | Deploy from your computer | [Deploy from your computer](/deploy-from-cli) |

## Common tasks

| I need to | Do this | Details |
| --- | --- | --- |
| Ship a new image | `levelrail-cli apps deploy NAME --image IMAGE` | [Deploy and roll back](/deploying-apps-deploy-and-roll-back) |
| Undo a bad deploy | `levelrail-cli apps deploys rollback-to NAME DEPLOY_ID` | [Deploy and roll back](/deploying-apps-deploy-and-roll-back) |
| Restart without a new image | `levelrail-cli apps restart NAME` | [Operate a running app](/deploying-apps-operate) |
| Apply env or secret changes | `levelrail-cli apps apply NAME` | [Configure an app](/deploying-apps-configure) |
| Find out why a deploy failed | `levelrail-cli apps diagnose NAME` | [Deploy and roll back](/deploying-apps-deploy-and-roll-back) |
| Run a command in the container | `levelrail-cli apps exec NAME -- CMD` | [Operate a running app](/deploying-apps-operate) |

Domains and TLS, managed databases, and git provider setup have their own pages: [Domains and ingress](/domains-and-ingress), [Managing databases](/managing-databases), and [Git integrations](/git-integrations).

## The model in one minute

- **An app is desired state.** It is a record: an image, a port, and the settings around them. Saving it changes the record. A level-triggered reconciler then converges the running containers to match. Nothing is edge-triggered, so a missed event never leaves an app out of sync.
- **One mutation changes the image.** `POST /api/v1/apps/{name}/deploys` points the app at a tag and returns immediately. A rollback is the same call with an older tag. `apps rollback`, the dashboard rollback button, and automatic rollback on a crashloop all use it, so there is no second code path that can drift.
- **Traffic only moves once the new container is ready.** The readiness probe has to pass before the old container is drained. If it never passes, the old container keeps serving and the deploy fails with a reason. The exception is a single-replica app with a writable volume or a fixed host port or stream port: two writers could corrupt the data, so the old container is stopped first and restarted if the new one fails (see [Pinned host ports](/deploy-safety#pinned-host-ports)). An app that only keeps uploads or cache on its volume can set `runtime.volume_overlap: true` to keep the zero-downtime overlap; the operator default is the `deploy.stop_first_default` setting.

## App kinds

`GET /api/v1/apps` and `GET /api/v1/apps/{name}` return `app_kind` (`web`, `api`, `worker`, `cron`, `database` or `static`) and `kind_source` (`spec`, `probe` or `heuristic`) so a client can pick a card that fits. An app with scheduled jobs and no port or domain is `cron`, one with neither port nor domain is `worker`, a database image with no domain is `database`, a `build.type: static` app is `static`. Anything that serves is `web`, or `api` when its readiness path starts with `/api`, `/v1`, `/graphql` and similar, or when it is a port-only service with a bare health path. The kind is a hint: no probe content type is stored today, so `probe` is reserved and `heuristic` means a guess from names and paths. The list also carries a small `summary` (readiness, last deploy time, replicas, and for cron apps the job count, next run and last run status) built from data already loaded. It may also carry `restarts` (Docker restart count summed over replicas), `restarts_increasing` and, for SQL databases Levelrail runs, `db_size_bytes`. Those are read live from the node only for the apps on the requested page, cached for `apps.summary_cache_seconds` (default 30, 0 turns them off), bounded by `apps.summary_cache_max_entries` and `apps.summary_timeout`, and left out when the node does not answer in time.

## Image size, log search and build context

These are beta and have not been tested on a live server.

- **Image history.** The deploy history shows the image size of each successful deploy and marks one that grew over the deploy before it by at least [`deploy.image_growth_warn_percent`](/runtime-settings-deploys#deploy) (default 50). From the CLI, run `levelrail-cli apps image-history NAME`.
- **Deploy log search.** The deploy history can search the logs of recent deploys for a piece of text, without regard to case. From the CLI, run `levelrail-cli apps deploy-search NAME --match TEXT`. Masked values are never matched. The limits are the [`deploy.log_search_attempts`, `deploy.log_search_matches` and `deploy.log_search_timeout`](/runtime-settings-deploys#deploy) settings.
- **Build context warning.** When the build context, measured after `.dockerignore`, is larger than [`build.context_warn_mb`](/runtime-settings-deploys#build) (default 200 MiB, 0 turns it off), the build log shows the size and suggests a `.dockerignore` entry.

## Guides

<CardGroup cols={2}>
  <Card title="Create an app" href="/deploying-apps-create">Start from a template, a Docker image, a git repository, Docker Compose or an app.yaml.</Card>
  <Card title="Deploy and roll back" href="/deploying-apps-deploy-and-roll-back">Watch a rollout, read a failed deploy, and return to a known-good release.</Card>
  <Card title="Configure an app" href="/deploying-apps-configure">Save semantics, pending changes, env vars, secrets, health checks and resource limits.</Card>
  <Card title="Promote and clone" href="/deploying-apps-promote-and-clone">Move an image between environments, approve protected deploys and clone an environment.</Card>
  <Card title="Operate a running app" href="/deploying-apps-operate">Restart, stop, exec, logs, scheduled tasks, leftovers and node removal.</Card>
  <Card title="Reference and troubleshooting" href="/deploying-apps-reference">The API and CLI quick reference, known limits and common deploy failures.</Card>
</CardGroup>

## Next steps

<CardGroup cols={2}>
  <Card title="Rollback" href="/rollback">One-click and automatic rollback in depth.</Card>
  <Card title="Deploy safety" href="/deploy-safety">Freeze windows, stale deploys, and what protects a rollout.</Card>
  <Card title="Deploy failures" href="/deploy-failures">How failures are structured and explained.</Card>
  <Card title="app.yaml reference" href="/app-spec-reference">Every field of the deployment spec.</Card>
  <Card title="Git integrations" href="/git-integrations">Trigger deploys from pushes and pull requests on your git provider.</Card>
  <Card title="Domains and ingress" href="/domains-and-ingress">Custom domains and HTTPS certificates.</Card>
  <Card title="Managing databases" href="/managing-databases">Attach Postgres, MySQL, Redis, and others.</Card>
  <Card title="CLI reference" href="/cli-reference">Every command, flag, and exit code.</Card>
</CardGroup>
