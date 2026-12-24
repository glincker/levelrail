---
title: "Protected apps"
description: "What protecting an app stops, what stays allowed, and how to unprotect it."
---

Use this page to see what a protected app refuses, for a plain app and for one service of a compose stack.

A protected app refuses deploys, rollbacks, promotes, scaling, config writes and deletion with HTTP 423 until someone unprotects it. Unlike a freeze window there is no override flag: unprotect first. Reads, logs and metrics keep working.

```
levelrail-cli apps protect web --reason "customer demo week"
levelrail-cli apps protect web --status
levelrail-cli apps unprotect web
```

What the protection stops, for a plain app and for one service of a compose stack (protect the service by its app name, for example `shop-db`):

| Action | On a protected app |
| --- | --- |
| Deploy, build, rollback, promote, canary or split change, scaling, restart, stop | Refused with 423 |
| Env, secrets, files, volumes, connections, domains, health check, placement and other config writes | Refused with 423 |
| Delete the app, its project or its environment, move it to another project or node | Refused with 423 |
| Compose deploy, rollback, template upgrade or bundle import that would change or remove a protected service | The whole deploy is refused before the stack is touched. The answer names every protected service, what would change and the command that unlocks it |
| Compose deploy that leaves the protected service as it is | Runs. The protected service is not saved, recreated or pruned |
| Compose redeploy (recreate) that includes a protected service | Refused with 423, recreate the other services one by one |
| Domain attach, move or park, go-live and www setup that would attach a host, base domain backfill | Refused with 423 or skipped with the reason. Plans and dry runs stay open |
| Domain edit on another service of the stack | Runs. The protected service keeps its env and is not restarted, and the answer lists it as skipped |
| Git push, poll, release tag, build hook | Refused with an entry in the event history. Push or deploy again after unprotecting |
| Git push to a compose stack with a protected service | Follows the compose rule above: it runs when the protected service stays as it is. Otherwise nothing is deployed, the attempt fails with the reason and the protected service gets an entry in its event history |
| Git push to an app that also deploys other services | The other services deploy. A protected one is left as it is, counted as failed in the answer and gets an entry in its event history |
| Scheduled secret rotation | Waits, with one entry in the event history, and runs after unprotecting. A shared secret waits while any app using it is protected. If you rotate a shared secret by hand, the answer names the protected apps: they keep running on the old value and are restarted after unprotecting. A second rotation also replaces the previous copy they may still depend on |
| Scheduled deploy, restart or stop | Skipped, with the reason in the schedule's history |
| Deploy that was already queued or held | Waits until the app is unprotected |
| Pipeline deploy, promote or rollback step | The step fails with the reason |
| Bulk actions | The protected app is skipped, also in the dry run |
| Reads, logs, metrics, backups, starting a stopped app, aborting a rollout or canary | Allowed |
| Draining or disabling a load balancer upstream, turning self-healing off, removing a restart schedule | Allowed |
| Automatic rebuild of the commit that already runs, after its image was lost | Allowed, so a protected app does not stay down |
| Preview teardown (closed pull request, expiry or manual delete) | Allowed. It removes the whole preview, also a preview service you protected |
| Traffic controls (maintenance page, WAF, rate limits), scheduled tasks, node drain and evacuation | Allowed |

If the protection cannot be read, the action is refused. The same is shown up front: the compose stack page and `levelrail-cli compose status` list the protected services, with the command that unlocks each on the page, and so does the template upgrade plan.

Protecting needs a reason, and both protect and unprotect appear in the app's event history. This is separate from `apps lock`, which only holds new builds back from going live. The API is `GET`, `PUT` and `DELETE /api/v1/apps/{name}/protection`.
