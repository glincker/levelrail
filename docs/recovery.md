---
title: "Recover after an outage"
description: See every backup, job, function call, webhook delivery, deploy and pipeline run that failed in a time window, and rerun them with one command.
"og:url": "https://docs.levelrail.com/recovery"
---

When a server, a registry, DNS or a storage bucket was down for a while, work fails in many places at once. Recovery lists it for one time window and reruns what you confirm.

```bash
levelrail-cli recover --since 2h --dry-run
levelrail-cli recover --since 2h
```

The first command prints the plan and starts nothing. The second asks once, then reruns one item at a time: backups, scheduled jobs, function calls, webhook deliveries, and pipeline runs last.

## The command

| Flag | Meaning |
| --- | --- |
| `--since`, `--until` | The window: an age such as `2h` or `3d`, or an RFC3339 time with its zone. Default: the last 24 hours. At most 30 days. |
| `--kind` | Only `backup`, `job`, `function`, `webhook` or `pipeline`. Repeat it or use a comma list. |
| `--app` | Only one app. Webhooks and managed database backups belong to no app, so they are not listed then. |
| `--include ID` | Also rerun an item that needs your pick. Repeatable. |
| `--dry-run` | Print the plan only. |
| `--yes` | Do not ask. |
| `--wait` | Wait for each rerun and report how it ended. |
| `--json` | Print one JSON document. |

Each item is read again right before its rerun and is skipped when it changed. A rerun is never sent twice: when the answer is lost, the item is read once more and reported as started or unclear.

| Result | Meaning |
| --- | --- |
| `started` | The server accepted the rerun. It is not finished yet. |
| `succeeded`, `failed`, `still_running` | With `--wait`: how this rerun ended. |
| `skipped_by_server` | With `--wait`: the job's own rules skipped the run. |
| `already_fine` | It succeeded since, is running, or a newer attempt replaced it. |
| `left_out` | It cannot be rerun or it changed, the reason is next to it. |
| `needs_pick` | Not started. Name it with `--include`. |
| `refused` | The server said no to this item. |
| `unclear` | The answer was lost and nothing shows that it started. Check it before you try again. |
| `not_checked`, `not_tried` | It could not be read, or the run ended early after a 401, a 429 or Ctrl-C. |

The exit code is not 0 when anything was refused, unclear, not checked or not tried, and with `--wait` when a rerun failed or was still running.

## Compose database backups

A failed backup of a database service in a compose app is listed with the other backups, with the app in `app` and the service in `service`. It follows your access to that app. When a newer backup of the same service succeeded, it is already fine and is not run again.

## Control plane and mail backups

The `control_plane` kind lists a failed local snapshot (`local`) and a failed off-box backup (`offbox`) of this server. The `mail` kind lists a mail app whose last scheduled or manual backup failed or was cut off. Both need `root`, and show as `no_access` without it.

Only the last outcome is stored for these, so each shows at most one row per backup. The local snapshot result and manual mail backup results do not survive a restart. A newer good backup means it is already fine. With `app` set, control plane backups are not listed.

## Failed deploys

The `deploy` kind lists apps whose newest deploy failed or was refused in the window. A newer attempt means it is already fine, so the app is not listed. The dashboard reruns it with the build retry route, which builds the branch again. Freeze windows and deploy approval hold that rerun as they hold a push.

Failures from outside the app (registry, git host, Docker, or a control plane restart) are part of a plain rerun. Any other failure, such as a compile error, is listed with `build_error` and runs only when you tick it. A deploy that did not build from git is listed but cannot be rerun here.

## Pipeline runs that need your pick

A rerun repeats the old run at its old commit. It can replace a newer deployment, and its result can start other pipelines through an [`on: pipeline`](/pipelines-chaining) trigger. A run that can do either, or whose effects cannot be read, is never part of a plain rerun. The plan shows the reason, and you name the run with `--include`.

The rerun repeats the jobs that did not succeed and keeps the run id.

## Moves and restores a restart cut off

A move with volumes and a volume restore stop the app while they copy. When the control plane restarts in the middle, the app stays stopped. Nothing is started or deleted by itself: the Recover page and the app's Storage page list it, with how far it got and where the complete files are.

```bash
levelrail-cli recover interrupted list
levelrail-cli recover interrupted list shop
```

| Command | What it does |
| --- | --- |
| `recover interrupted start <app>` | Starts the app with the files it has now. For a move, on the server it is placed on. |
| `recover interrupted finish <app>` | Runs the move again. Every volume is copied from the start. |
| `recover interrupted put-back <app>` | Puts the files from before the restore back, then starts the app. |
| `recover interrupted again <app>` | Runs the restore again, then starts the app. |

Each command shows the plan first and does it with `--yes`. `--leave-stopped` does the work without starting the app (not for `finish`), and `--id` picks one when several things of an app were cut off.

- `put-back` is only offered when the copy of the earlier files is known to be complete. A copy without that proof, such as one from an older version, is named and left to you.
- When the app's server does not answer, its files are not checked. That does not mean that files are missing.
- While a cut off restore waits for your decision, the app cannot be started another way: the start button, bulk and scheduled starts, wakes and moves are refused, because the volume may be half filled. Scheduled backups of that volume are skipped, with the reason in its backup history.
- If a helper container from before the restart may still write into the volume and cannot be ended, nothing is started or copied, and the item stays open.
- The copy is kept after `put-back`. Until you decide, volume cleanup does not offer it.
- An app in a protected environment can be started, but `finish`, `put-back` and `again` are refused.

The routes are `GET /api/v1/recovery/interrupted`, `GET /api/v1/apps/{app}/interrupted-work` (both `read`) and `POST /api/v1/apps/{app}/interrupted-work` (`root`), which needs the `plan_hash` that was shown.

## API

`GET /api/v1/recovery?since=&until=&kind=&app=` needs `read` and changes nothing.

```json
{
  "since": "2026-05-04T08:00:00Z",
  "until": "2026-05-04T10:00:00Z",
  "generated_at": "2026-05-04T10:00:00Z",
  "failed": 1,
  "can_rerun": 0,
  "needs_pick": 1,
  "not_checked": [],
  "kinds": [
    {
      "kind": "pipeline",
      "state": "ok",
      "more": false,
      "items": [
        {
          "kind": "pipeline",
          "id": "run_1",
          "app": "web",
          "name": "ship #12 (main)",
          "status": "failed",
          "failed_at": "2026-05-04T09:10:00Z",
          "failure": "job build failed",
          "failures": 2,
          "can_rerun": true,
          "side_effects": ["runs_command", "deploys"],
          "needs_pick": true,
          "pick_reasons": ["deploys"],
          "pick_text": "it can deploy an old commit to web",
          "rerun": { "known": true, "targets": ["web"] }
        }
      ]
    }
  ]
}
```

| Field | Values |
| --- | --- |
| `kinds[].state` | `ok`, `not_checked` (could not be read), `no_access` (your access does not include it), `off` (not set up) |
| `kinds[].more` | `true` when further failures may exist. At most 50 items are listed per kind. |
| `failures` | Failed attempts in the window behind this row. Backups, jobs and pipelines on one branch are grouped to the newest failure. |
| `blocked` | `succeeded_since`, `running`, `newer_failure`, `disabled`, `protected`, `no_permission`, `chained`, `gone`, `unavailable`. Set when `can_rerun` is `false`, with a sentence in `blocked_text`. |
| `side_effects` | `runs_command`, `sends_call`, `deploys`, `starts_pipelines`. The last two are only worked out for a run that can be rerun. |
| `needs_pick` | `true` when the item may only be rerun by name. `pick_reasons` holds `deploys`, `starts_pipelines`, `newer_deployment`, `build_error` or `unknown`. |
| `rerun` | Pipeline runs only: the deploy targets, the pipelines it can start, and whether a target was deployed since. |

`can_rerun` at the top counts what a plain rerun covers, `needs_pick` counts the rest that can be rerun. You only see failures of apps and databases you can open. A kind that could not be read is named in `not_checked`, so an empty list is not mistaken for a clean one.

There is no bulk rerun route. Each kind keeps its own route and its own permission check:

| Kind | Route | Needs |
| --- | --- | --- |
| Database backup | `POST /api/v1/databases/{database}/backups` with `target_id` | `write_sensitive` |
| Volume backup | `POST /api/v1/apps/{app}/volumes/{volume}/backups` with `target_id` | `write_sensitive` |
| Compose database backup | `POST /api/v1/apps/{app}/compose-db-services/{service}/backups` with `target_id` | `write_sensitive` |
| Control plane snapshot | `POST /api/v1/system/backups` | `root` |
| Control plane off-box backup | `POST /api/v1/system/control-plane-dr/run` | `write_sensitive` |
| Mail backup | `POST /api/v1/mail/backups` with `app` | `root` |
| Job | `POST /api/v1/apps/{app}/jobs/{id}/run` | `root` |
| Deploy | `POST /api/v1/apps/{app}/builds/{id}/retry` | `deploy` |
| Function call | `POST /api/v1/function-invocations/{id}/retry` | `deploy` |
| Webhook delivery | `POST /api/v1/event-webhook-deliveries/{id}/replay` | `root` |
| Pipeline run | `POST /api/v1/apps/{app}/pipeline-runs/{id}/rerun?failed=true` | `deploy`, and what its steps need |

## What is not listed

- One-off jobs and base backups.
- Pipelines that belong to a project or to the instance.
- Status page webhooks. They keep what they miss while paused and ask before they send it: `levelrail-cli status-page webhooks missed <id>` and `resend <id>`, or the status page settings.
- Bucket webhooks. Failed deliveries can be sent again together from the bucket's webhook list.
- Incoming git webhooks.
- Runs you cancelled, and job runs skipped by a concurrency policy or a freeze.
- Function calls and webhook deliveries for team members, who cannot open those lists.
