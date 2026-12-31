---
title: "Container engines on macOS"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "macOS engines"
description: Which container engines levelrail-cli finds on a Mac, in what order, and how much each one has been tested.
"og:url": "https://docs.levelrail.com/macos-engines"
---

On a Mac, Levelrail can use any engine that serves the Docker Engine API on a local socket. Docker Desktop is not required. This applies to local development and building; server installs are Linux only.

## How the engine is found

The first setting or socket that answers wins:

1. `APP_CONTAINER_RUNTIME_SOCKET`
2. `DOCKER_HOST`
3. The active Docker context (`DOCKER_CONTEXT`, or `currentContext` in `~/.docker/config.json`). Only local (`unix://`) contexts are used. A context you set in `DOCKER_CONTEXT` or chose with `docker context use` is used or the command stops and names it; no other engine takes its place.
4. `/var/run/docker.sock`
5. Per-user sockets: `~/.docker/run`, `~/.docker/desktop`, Colima, OrbStack, Rancher Desktop (`~/.rd/docker.sock`), Lima, then Podman machine sockets.

The server and agent treat `APP_CONTAINER_RUNTIME_SOCKET` and `DOCKER_HOST` as final: if the one you set does not answer, they do not try another.

## What is tested

| Engine | Status |
| --- | --- |
| Docker | Proven. |
| Colima, OrbStack, Rancher Desktop, Lima | Best effort. |
| Podman machine | Best effort, not tested on a real machine. |

A dated OrbStack check of `levelrail-cli dev` is in [Container runtimes](/container-runtimes). OrbStack needs a paid license for business use.

## Without the docker command

- `levelrail-cli dev` with the server image, and `deploy --build-local`, use the `podman` command when `docker` is not installed. For `dev` this works only when the engine found is Podman. A rootful Podman machine is likely needed, because the server container mounts `/var/run/docker.sock`.
- BuildKit is reached through the engine's own API, so server and agent builds need no `docker` command. `deploy --build-local` runs the build with a command line tool.
- Podman has no embedded BuildKit. See [Podman notes](/container-runtimes#podman-notes).
- `databases pull` and the offline bundle commands also use `podman` when `docker` is not installed.

## No engine found

Start one (`colima start`, `podman machine start`, Rancher Desktop or Docker Desktop), run Levelrail in its own VM with `levelrail-cli vm init`, or deploy to a remote server.
