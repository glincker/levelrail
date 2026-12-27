# Clean stops

A deploy stops the old container. A process that ignores the stop signal is killed after the wait (10 seconds by default), which makes each deploy slower and can cut running requests.

## What is measured

A stop counts as forced when the container was asked to stop, exited with code 137 and was not killed for memory. These are left out: a `docker kill` by hand, out of memory kills, and stops right after a failed health check. Worker processes are measured too and show on the app timeline as `Worker <name>`. The app's clean or forced state, the attention item and the fix judge the web process only. Servers with an agent send no exit code, so their apps show "not measured on this server", which does not mean clean.

## See it

- Dashboard: **How apps stop** on the Update center page for all apps, the clean stops card on the app's Services page, and the app timeline.
- CLI: `apps stops` for all apps you can read, `apps stops <app>` for one.
- API: `GET /api/v1/stops`, `GET /api/v1/apps/{name}/stops`.

## Why

| Reason | What it means | Fix |
| --- | --- | --- |
| No handler | The main process has no handler for the container's stop signal | Turn on `init` |
| Init first | It handles the signal but did not stop. As the first process it may ignore the signal (Node and Python do this) | Turn on `init` |
| Slow | `init` is on, or was tried and put back | Raise `stop_timeout`, which makes deploys longer |
| Not measured yet | The wait was raised and no stop has used it | Restart or deploy, then look again |
| Shell wrapper | A shell runs the command and does not pass the signal on | Put `exec` before the final command yourself |
| Not known | The process could not be read (exec access is off) | Nothing automatic |

`init` does not help a shell wrapper.

## Fix and check

`apps stops fix <app>` (or the button, or `POST /api/v1/apps/{name}/stops/fix`) saves one [runtime option](runtime-options.md), waits for the container to be recreated, restarts the app and measures the next stop. If the app is still killed, the old value is put back.

The container is replaced twice, three times if the old value is put back. An app with one replica is unavailable while it is replaced, so run the fix when a short outage is acceptable. The measured stop comes when the previous release is removed, so the check can take as long as the previous release hold.

It needs the sensitive write ability. It is refused for agent tokens, protected apps, environments that need approval, under an emergency lock, with self-heal off, when the running container cannot be read, and while other saved changes wait (restart or deploy them first). `--dry-run` shows the plan, and `--all` fixes apps one at a time.

## Limits

- Worker stops are timeline entries only, there is no fix for them.
- Kubernetes apps and static sites show no recorded stop.
- A check's status is kept in memory, so a control plane restart during a check ends it: the new value stays and is not put back. Look at the next stop with `apps stops <app>`. The stops themselves are kept.
- A kill that arrives well before the allowed wait is not counted: something else sent it.
- Docker `kill` events now also appear in the live Docker events view.

Settings: `apps.clean_stop_window`, `apps.clean_stop_attention_forced`, `apps.clean_stop_wait_factor`, `apps.clean_stop_unhealthy_window`.
