---
title: "Run it on your laptop"
icon: "/assets/icons/download-simple.svg"
sidebarTitle: "Run on your laptop"
description: Start a private Levelrail instance on macOS, Windows or Linux with one command, deploy apps to name.localhost addresses, and reset it whenever you like.
"og:url": "https://docs.levelrail.com/local-development"
---

`levelrail-cli dev` runs a complete control plane on your own machine, bound to `127.0.0.1`, with its own data directory. Nothing on it is reachable from the network, and it needs no domain and no DNS.

## Start it

You need Docker running and the `levelrail-cli` command. What runs the server depends on your machine:

- **macOS and Windows:** nothing else to install. When `dev` finds no `levelrail` binary, it downloads the published server image of the same version as your CLI and runs it in Docker. See [The server in Docker](#the-server-in-docker).
- **Linux:** put the control plane binary next to `levelrail-cli` or on your `PATH`. Take `levelrail-linux-amd64` or `levelrail-linux-arm64` from the [releases page](https://github.com/glincker/levelrail/releases) and rename it to `levelrail`.

A `levelrail` binary next to the CLI or on your `PATH` always wins. To run your own build, pass it with `--bin ./levelrail` (see [Build from source](/installing#option-3-build-from-source)).

```bash
levelrail-cli dev
```

The command checks that Docker answers, checks which ports are free (see [Ports](/desktop-runtime#ports)), starts the control plane, waits until it is healthy, prints the dashboard address and a one-time setup link, and opens that link in your browser so you create your own admin account. Once the account exists the link is gone. An instance created by an earlier release keeps its generated admin in `local-admin.json` inside the data directory (mode `0600`). Press Ctrl-C to stop; the control plane shuts down cleanly.

| Flag | What it does |
| --- | --- |
| `--port N` | Dashboard port. Default is the saved port, else 8080 or the next free port. |
| `--http-port N`, `--https-port N` | App ingress ports. Default is the saved port, else 80 and 443 or free high ports. |
| `--data-dir DIR` | Where the instance keeps its data. Default is a per-user directory under `~/.local/share`, or `APP_DEV_DATA_DIR`. |
| `--no-open` | Do not open a browser. |
| `--reset` | Delete the instance's data first and start fresh. |
| `--bin PATH` | Control plane binary to run, or `APP_DEV_CONTROL_PLANE_BIN`. |
| `--image REF` | macOS and Windows: run this server image in Docker even when a binary is installed. `APP_DEV_IMAGE` changes the image used when there is no binary. |

From another terminal:

```bash
levelrail-cli dev status    # running or not, dashboard address, data directory
levelrail-cli dev stop      # same as Ctrl-C in the first terminal
```

`dev` never reads `APP_DATA_DIR`, so a server data directory in your environment cannot be wiped by mistake, and a reset refuses any non-empty directory it did not create.

## The server in Docker

On macOS and Windows without a binary, `dev` starts two containers from one image, `ghcr.io/glincker/levelrail` tagged with your CLI's version:

- **The server** has the Docker socket, which it needs to run your apps and which gives it control of every container in that Docker engine. It is not a privileged container, runs with only three capabilities (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`), and listens on the loopback address of Docker's virtual machine.
- **The port publisher** opens the dashboard and app ports on `127.0.0.1` and passes connections to the server. It has no Docker socket, no access to your data, no capabilities and a read-only file system.

The instance's data is in a Docker volume, not in the data directory, which keeps only the ports, the log and the state of the running instance. `--reset` and the dashboard's **Reset** button delete the volume. Stopping `dev` removes both containers and keeps the volume, so the next start continues where you left off.

- Every `dev` subcommand works the same way. `dev status` also prints the container name.
- `APP_*` variables from your shell are not passed to the server.
- To upgrade, update the CLI and start `dev` again. The dashboard cannot upgrade this instance in place.
- A CLI built from source has no published version, so it uses the `edge` image. Pass `--image` to choose another.
- The `docker` command must be on your `PATH`, the engine must run Linux containers, and it must be on this machine. A remote `DOCKER_HOST` is refused.
- Raw TCP and UDP ports that the ingress opens for an app are not published. HTTP apps and ports Docker publishes itself are.
- A data directory that already holds an instance made with a binary is refused, so its data is not hidden by an empty one. Pass `--bin` or another `--data-dir`.

## Where your apps live

Every app without a custom domain gets `<app>.localhost`. Browsers and most operating systems resolve `*.localhost` to your own machine with no DNS, so the address works the moment the app is deployed. The internet-facing `sslip.io` fallback is turned off in this mode.

The ingress listens on port 80 when it is free and falls back to 8081 (and 8443 for the unused TLS listener) when it is not, which is always the case for a non-root user on Linux. The exact address is shown in the dashboard, in `levelrail-cli apps create` output and in `dev status`, for example `http://hello.localhost:8081`.

Local apps are served over plain HTTP, because there is nothing to protect on a loopback interface and a browser warning for a private certificate authority would only get in the way. Nothing needs to be trusted.

```bash
levelrail-cli login --api-url http://localhost:8080
levelrail-cli apps create --name hello --image traefik/whoami:latest --port 80
curl http://hello.localhost:8081/
```

## macOS and Docker Desktop

The control plane finds the Docker socket on its own, in this order: `APP_CONTAINER_RUNTIME_SOCKET`, `DOCKER_HOST`, `~/.docker/run/docker.sock` (Docker Desktop), `~/.docker/desktop/docker.sock`, Colima and Rancher Desktop sockets, the rootless Linux socket, then `/var/run/docker.sock`. If none accepts a connection, `dev` stops with the fix for your platform.

Docker Desktop runs containers in a virtual machine, so a container's own address is not reachable from the host. Levelrail does not depend on it: the ingress dials each app through the port Docker publishes on `127.0.0.1`, which works the same on Docker Desktop and on Linux.

## Reset

The dashboard shows a banner on every page of a local instance with the data directory and a **Reset** button. Reset deletes the instance's data and relaunches it with a new setup link, printed in the terminal that runs `dev`. Reset needs that terminal: an instance started some other way shows the banner without the button.

Stopping or resetting does not remove containers that apps already started. Remove them with `docker rm -f` when you are done.

## Experimental: managed VM on macOS

On Apple silicon Macs, an experimental private Linux VM can run Levelrail instead of `dev`, so apps run isolated from your files. It is not yet proven outside one test Mac. See [Desktop runtime](/desktop-runtime).

## What it is not

Local mode is for developing and trying things out. It is not a way to host anything for other people: it refuses to bind a non-loopback address, serves plain HTTP, and keeps its data in a folder in your home directory. For a real server, see [Installing](/installing).

<Note>
Checked on macOS (Apple silicon) with Docker Desktop. The same code path runs on Linux, where unprivileged users always get the 8081 and 8443 ingress ports.
</Note>

## Next step

When you are ready for a real server, follow [Getting started](/getting-started).

## Token sign-in for test browsers

`scripts/dev-local.sh` creates a new random token on every start of the dev instance (`dev-login-token`, mode 0600, outside the repo), so a URL from an earlier run stops working, exports it as `APP_DEV_LOGIN_TOKEN` and prints a ready URL of the form `http://127.0.0.1:<web port>/api/v1/auth/dev-login?token=...&next=/`. Opening it signs the browser in as the `dev` user and redirects to `next`, a same-origin path only, so browser automation skips the interactive sign-in approval.

The route answers 404 unless every check passes: a non-release build with `APP_DEV_MODE=1`, a token of at least 32 characters, `APP_PUBLIC_HOST` set to `localhost` or `127.0.0.1`, and a loopback remote address and Host header. The token is read from the query only, is rate limited, is never logged, and each use is recorded as a dev token sign-in in the audit log.

The route also answers 404 when the request carries `X-Forwarded-For`, `X-Forwarded-Host` or `Forwarded`, for a wrong token, and when the `dev` user is disabled or has a second factor enrolled. Keep Vite bound to loopback (the script passes `--host 127.0.0.1`); do not expose it through a proxy or tunnel.

Never set `APP_DEV_LOGIN_TOKEN` on a real install. Release builds ignore it.
