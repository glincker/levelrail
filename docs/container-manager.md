---
title: "Container manager"
description: "Watch docker events live, see every named volume with its owner and mount state, and remove one safely, from the dashboard, the CLI or the API."
"og:url": "https://docs.levelrail.com/container-manager"
---

The container manager gathers the day to day Docker views in one place: a live events feed, a volume inventory and the pages you already use for files, images and disk.

## Docker events

`GET /api/v1/system/docker/events` is a server-sent stream of container events (start, stop, die, oom). Each event carries only the time, type, action, container name, owning app, node and the exit code of a die. Environment values and labels are never sent. The caller needs the root ability because daemon activity is fleet wide.

```
levelrail-cli system events --app web
levelrail-cli system events --node edge-1 --json
```

Pass `node` to read a connected agent's daemon. When a stream is faster than the reader, the extra events are dropped and the next event reports how many in `dropped`. The rate and buffer limits are runtime settings, `events.docker_max_per_second` and `events.docker_buffer`, under Observability.

## Volumes

`GET /api/v1/system/volumes` lists every named volume this instance created with its size when the driver reports one, owner (an app or `database:<name>`), whether a container has it mounted, and the apps that use it.

```
levelrail volumes list
levelrail volumes inspect app-web-data
levelrail volumes rm app-old-data
levelrail volumes rm app-web-data --force --yes
```

`volumes rm` destroys the volume data, so it asks first. Without a terminal (scripts, CI), pass `--yes`.

Removal rules:

- A volume mounted by any container, running or stopped, is refused.
- A protected volume is refused.
- A volume owned by an app or database is refused unless you pass `--force`. The API needs `force=true` and `confirm=<volume name>`.
- Every removal is written to the audit log.

Removing needs the root ability, the same as the orphaned volume cleanup.

## Related pages

- [Volume files](/volume-files): browse and edit files inside a volume.
- [Images](/images): image inventory, layers and retention.
- [Storage and volumes](/storage-and-volumes): how apps attach volumes.
- [Janitor](/janitor): scheduled cleanup and disk usage.
- Terminal and exec: open an app's shell from the app page, or run `levelrail exec`.
