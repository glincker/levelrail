---
title: "Deployment hub"
description: "A fleet wide view of what is running, what is waiting and why, what changed recently, and how loaded each builder and pipeline runner is."
"og:url": "https://docs.levelrail.com/deployment-hub"
---

The hub shows work across every app you can read. Open it in the dashboard under
Deployments, Hub. It has three views, and the open view and its filters are kept
in the URL, so a filtered view can be shared or bookmarked.

| View | What it shows |
| --- | --- |
| Queue | Running and waiting builds, deploys, pipeline runs and pipeline jobs, with what blocks each waiting row and how long it has waited |
| Recent | Recent deploys and pipeline runs with their stages, cache use and node |
| Runners | The control plane and build nodes with build slot use, waiting builds, running pipeline jobs and host pressure |

## Blockers

| Blocker | Meaning |
| --- | --- |
| `slot` | Waiting for a free build slot |
| `project_slot` | The app's project already runs as many deploys as its limit allows |
| `memory_pressure` | Held until host memory pressure eases |
| `queue_paused` | An operator paused or is draining the build queue |
| `freeze` | A freeze window or the emergency lock, with the end time when one is set |
| `approval` | Waiting for someone to approve |
| `runner` | No node that matches the job can take it yet |
| `app_busy` | Behind the current deploy of the same app |
| `concurrency` | Behind another run in the same concurrency group |
| `dependency` | A pipeline job waiting for earlier jobs |
| `node_offline` | A deploy waiting for its offline server, with the time the wait ends |
| `held` | A deploy held for another reason |
| `starting` | Nothing blocks it, it starts on the next pass |

## Cancel

A row offers Cancel only when you may deploy that app. It uses the same cancel
route as the app's own pages, and the dashboard asks you to confirm. A deploy
that already took traffic cannot be canceled, roll it back instead.

## Who sees what

Rows are limited to the apps you can read, including project, environment and
stack rules. An agent without production access does not see production apps.
Blockers are codes, so a row never names another app. Runner rows are totals
across the fleet and carry counts only.

## CLI

```bash
levelrail-cli hub                      # recent runs and build nodes
levelrail-cli hub queue                # running and waiting work, then runners
levelrail-cli hub queue --state waiting --blocker approval
levelrail-cli hub queue --app web --json
```

Other filters: `--kind` (`build`, `deploy`, `pipeline_run`, `pipeline_job`) and
`--project` (a project id).

## API

`GET /api/v1/hub/queue` needs the read ability. It takes `app`, `kind`, `state`
(`running` or `waiting`), `blocker` and `project`. See the
[API reference](/api-reference). One response lists a bounded number of
unfinished rows and sets `truncated` when more exist.
