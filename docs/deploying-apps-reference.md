---
title: "App deploy API, CLI and troubleshooting"
sidebarTitle: "API and CLI quick reference, the Delivery tab, known limits and common deploy failures for Levelrail apps."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-reference"
---

## API and CLI quick reference

| Method | Path | Ability |
| --- | --- | --- |
| `POST` | `/api/v1/apps` | `write` |
| `GET` | `/api/v1/apps` | `read` |
| `GET` | `/api/v1/apps/{name}` | `read` |
| `PUT` | `/api/v1/apps/{name}` | `write` |
| `DELETE` | `/api/v1/apps/{name}` | `write` |
| `POST` | `/api/v1/apps/{name}/compose` | `deploy` (+ `root` if the file bind-mounts a host directory) |
| `POST` | `/api/v1/apps/{name}/deploy-spec` | `deploy` (+ `root` if any service bind-mounts a host directory) |
| `GET` | `/api/v1/apps/{name}/build-hooks` | `read` |
| `POST`, `PATCH`, `DELETE` | `/api/v1/apps/{name}/build-hooks[/{id}]` | `write:sensitive` (PATCH sets the source CIDR allowlist, see [Build hooks](/build-hooks)) |
| `POST` | `/api/v1/apps/{name}/builds` | `deploy` |
| `POST` | `/api/v1/build/detect` | `deploy` |
| `POST` | `/api/v1/apps/{name}/deploys` | `deploy` |
| `GET` | `/api/v1/apps/{name}/deploys` | `read` |
| `GET` | `/api/v1/apps/{name}/deploy-attempts` | `read` |
| `GET` | `/api/v1/apps/{name}/deploys/bisect?good=ID&bad=ID[&skip=ID]` | `read` |
| `GET` | `/api/v1/apps/{name}/deploys/compare?from=ID[&to=ID]` | `read` |
| `GET` | `/api/v1/apps/{name}/deploys/{deployId}/logs` | `read` |
| `GET` | `/api/v1/apps/{name}/deploys/{deployId}/steps` | `read` |
| `GET` | `/api/v1/apps/{name}/pending-changes` | `read` |
| `POST` | `/api/v1/apps/{name}/apply-pending` | `deploy` |
| `GET` | `/api/v1/apps/{name}/timeline` | `read` |
| `GET` `PUT` `DELETE` | `/api/v1/apps/{name}/health` | `read`, `write`, `write` |
| `GET` | `/api/v1/apps/{name}/promote/preview?to=ENV_ID[&target=NAME]` | `read` |
| `POST` | `/api/v1/apps/{name}/promote` | `deploy` |
| `POST` | `/api/v1/apps/{name}/restart` | `deploy` |
| `POST` | `/api/v1/apps/{name}/stop` | `deploy` |
| `POST` | `/api/v1/apps/{name}/start` | `deploy` |
| `PUT` | `/api/v1/apps/{name}/node` | `root` |
| `POST` | `/api/v1/apps/{name}/exec` | `root` |
| `GET` | `/api/v1/apps/{name}/terminal[?debug_copy=ID]` (WebSocket) | `root` |
| `POST` `GET` | `/api/v1/apps/{name}/debug-copies` | `root` |
| `DELETE` | `/api/v1/apps/{name}/debug-copies/{id}` | `root` |
| `GET` | `/api/v1/apps/{name}/candidate` | `read` |
| `POST` `DELETE` | `/api/v1/apps/{name}/candidate` | `deploy` |
| `POST` | `/api/v1/apps/{name}/candidate/promote` | `deploy` |
| `GET` | `/api/v1/apps/{name}/resource-recommendation` | `read` |
| `POST` `GET` | `/api/v1/apps/{name}/scheduled-tasks` | `write`, `read` |
| `GET` `PUT` `DELETE` | `/api/v1/apps/{name}/scheduled-tasks/{id}` | `read`, `write`, `write` |
| `POST` | `/api/v1/apps/{name}/scheduled-tasks/{id}/run` | `deploy` |
| `GET` | `/api/v1/deployments`, `/summary`, `/stream` | `read` |
| `GET` | `/api/v1/deploy-approvals`, `/{id}` | `read` |
| `POST` | `/api/v1/deploy-approvals/{id}/approve`, `/reject` | `deploy` |
| `GET` | `/api/v1/environments/{id}/clone/preview?new_environment_name=NAME` | `read` |
| `POST` | `/api/v1/environments/{id}/clone` | `deploy` |

The CLI groups below cover an app's own lifecycle. Run `levelrail-cli apps SUBCOMMAND -h` for any command's flags, and see the [CLI reference](/cli-reference) for the rest.

```bash
levelrail-cli apps create | list | get | delete | validate
levelrail-cli apps scale NAME --replicas N [--strategy rolling|recreate|blue-green]
levelrail-cli apps deploy | rollback | wait | promote | restart | stop | start | apply
levelrail-cli apps deploy-compose | deploy-spec | builds trigger
levelrail-cli apps deploys list | compare
levelrail-cli deployments list | summary | watch
levelrail-cli apps timeline | status | diagnose | resource-recommendation
levelrail-cli apps health | egress | secrets | env | vault-env
levelrail-cli apps exec | scheduled-tasks | auto-rollback | freeze
levelrail-cli apps environments clone-preview | clone
levelrail-cli deploy-approvals list | get | approve | reject
```

## Delivery tab

The app's **Delivery** tab shows one timeline of what happened to the app: deploys, builds, commit statuses posted to your git host, previews and connection changes. Items are grouped by day, newest first, and the list refreshes on its own while the tab is open.

- A header strip shows the connected source and its health, the status reporting connection and the last deploy.
- Filter by kind (deploys, builds, statuses, previews, integrations), by status, or search the title and detail text.
- A commit status row shows the git provider, the short commit SHA, the description and a link to the run or preview. If posting the status failed, the row is flagged and the masked error sits in a collapsed detail. A warning appears in the header while the latest status post is failing.
- A connection bound row links to the Integrations page.
- Use **Load more** to page back through older activity.

The data comes from `GET /api/v1/apps/{name}/timeline` and `GET /api/v1/apps/{name}/bindings`.

## Known limits

- **`apps rollback` needs a tag.** Use `apps deploys rollback-to` with a deploy ID to roll back without knowing the tag.
- **`GET /apps/{name}/deploys` is current reconcile status, not a log.** It keeps only the latest condition per controller and type. `GET .../deploy-attempts` is the append-only history.
- **Compose and `deploy-spec` are synchronous.** Neither streams build progress the way a single-service build does, so a large multi-service spec is a slow HTTP request. Each `deploy-spec` service gets its own entry in the deploy history as it starts, with its build log, so you can watch, cancel or roll back one service from its Deploys page.
- `replace` cancellation of a scheduled task run is best effort.

## Troubleshooting

### Common failures

| Error or reason | Where you see it | Fix |
| --- | --- | --- |
| `a deploy for this app is already running` (409) | `POST .../builds` or `POST .../deploys` | Wait with `levelrail-cli apps wait NAME`, or cancel the running build with `POST /api/v1/apps/{name}/builds/{id}/cancel`. |
| Any deploy reason such as `ReadinessFailed` | `apps deploys list` | See [Status reasons](/status-reasons) for the meaning and next step of every reason. |
| `image_pull_failed` (`manifest unknown`, `unauthorized`) | `apps deploys show NAME` | Verify the image name and tag, or add a registry credential in Settings > Registries. A private registry must be reachable from the control plane. |
| `registry_rate_limited` (`toomanyrequests`) | `apps deploys show NAME` | Add a Docker Hub token under Integrations, or wait out the limit. See [private registries](/private-registries#docker-hub). |
| Deploy stuck waiting for readiness | `apps deploys show NAME`, `apps timeline NAME` | Likely the readiness probe is failing, the app is not binding to the configured port, or the container crashed at startup. Check `levelrail-cli apps logs NAME --follow`. If the port is wrong, update it in the app settings and redeploy. If the readiness path is wrong, update the app spec. If the container is crashing, fix the code before redeploying. |
| `disk_full` (build fails with `insufficient disk space`) | `apps deploys show NAME` | The build node has less free space than `APP_MIN_BUILD_DISK_MB` (default 1024 MB, which is 1 GiB). On the control plane run `levelrail-cli janitor run` (it keeps live and rollback images) and `docker builder prune`, add disk if needed, or set `APP_MIN_BUILD_DISK_MB` and restart the control plane. |
| Container does not listen on the configured port | `apps logs NAME --follow` | Look for bind errors or startup failures and check the app's port setting matches what the process listens on. Update the port, or fix the code or configuration, and redeploy. |
| `apps wait` exits 5 | CI step | The deploy finished as a failure. Run `apps deploys show NAME` for the reason. |
| `apps wait` exits 6 | CI step | The wait timed out before the deploy finished. Raise `--timeout` or check the attempt's status. |

### Fix offered after a failed deploy

When `levelrail-cli up` or a directory `levelrail-cli deploy` fails and the server knows a likely fix, the CLI names it. At a terminal it shows each old and new value and asks `Apply and redeploy? [y/N]`. On yes it saves the change, redeploys once and follows the result, and the exit code is that of the last deploy.

It never asks with `--yes`, `--json`, CI mode or without a terminal. It prints the command to run instead, and JSON output carries it as `fix_command`. A fix that needs a value, or a failed build with no new image to redeploy, also only prints a command. `--watch` and static sites get no offer.

A port fix is kept by the next `up`. If your app spec or `--port` still names the old port, the CLI says so.

### Still stuck

For every failure code, see [Deploy failures](/deploy-failures). Run `levelrail-cli apps diagnose <name>` to explain a failed deploy or crash loop, and attach its output to a support request.

## For contributors

<Accordion title="For contributors: where this lives in the source">
- Backend: `internal/api/apps.go`, `apps_multi.go`, `apps_compose.go`, `deploys.go`, `promote.go`, `exec.go`, `resources_live_apply.go`, `scheduled_tasks.go`
- CLI: `cmd/levelrail-cli/apps*.go`
- Dashboard: `web/src/routes/apps/$name/*.tsx`
- An app is one or more `store.DesiredService` rows under one `store.App`. Redeploy goes through `setDesiredImage`, restart through `RestartService`, stop and start through `UpdateServiceSuspended`.
</Accordion>
