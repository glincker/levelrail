---
title: "SSH import and port takeover details"
sidebarTitle: "SSH and takeover"
description: "What the SSH import reads and never does, key hardening, moving an app between instances, and how the port takeover works."
"og:url": "https://docs.levelrail.com/migration-reference-hosts"
---

Details for [migrate over SSH](/migrate-over-ssh) and [same server](/migrate-same-server).

## How the SSH import works {#how-it-works}

- SSH is a transport only. The control plane opens one `direct-streamlocal@openssh.com` channel to the Docker socket (default `/var/run/docker.sock`) and speaks HTTP over it.
- There is no SSH session, no shell, no exec, no PTY, no port forwarding and no SFTP. A test fails the build if the code that does this references any of them.
- The old host's SSH server does the connecting to the socket, as the SSH user. Nothing is installed there.

## What it reads {#what-it-reads}

Every request is checked on the control plane before it is sent. Anything off this list is refused with a typed error and never leaves the process.

| Request | Used for |
| --- | --- |
| `GET /_ping`, `/version`, `/info` | Connection test, Docker version, Swarm detection |
| `GET /containers/json`, `/containers/{id}/json` | The app inventory: image, env, labels, ports, mounts, health check, limits |
| `GET /volumes`, `/volumes/{name}`, `/networks`, `/networks/{id}` | Counts and context |
| `GET /images/json`, `/images/{name}/json`, `/images/{name}/get` | Host built images, streamed as an image archive |
| `GET /containers/{id}/archive?path=...` | One volume copy, only for a path the container's own inspect lists as a mount destination |
| `GET /services`, `/tasks`, `/nodes` | Swarm sources (CapRover) |

## What it never does {#what-it-never-does}

- Any request that is not a GET: no create, start, stop, remove, exec, attach, build, commit, image pull or load, auth or session call.
- Logs, events, stats, exports and archives of paths that are not a mount of the container.
- Write to the old host in any way. Stopping apps there, changing DNS and removing the old platform stay your decision.
- Store the SSH key or password. They are held in the control plane process memory for the session (up to two hours by default, `APP_MIGRATE_HUB_PASSWORD_TTL`), never written to the database, settings or logs, never returned by the API, and zeroed when the session is forgotten or expires. Anyone who can read that process memory during the session can read them.
- Read the old platform's stored config. Env and settings come from the running containers only. Coolify's settings database, CapRover's data folder and Dokku's app folder are not read. Domains that live only in that stored config (for example a Dokku nginx file) have to be added after the plan.

The passphrase comes from `APP_IMPORT_SSH_PASSPHRASE` and a password from `APP_IMPORT_SSH_PASSWORD`. `--insecure-host-key` skips host key verification. It exposes the login to anyone on the path, so use it only on a network you control.

## Images and volumes {#images-and-volumes}

- **Images.** Host built images are streamed through the same tunnel (`GET /images/{name}/get`), loaded on the target node and verified by content and image ID. No `docker save` runs on the old host, and the Move images step needs no second login.
- **Volumes.** For a running container, each named volume is streamed with the container archive endpoint and unpacked into the staged app's volume. Extraction refuses names that leave the volume, never writes through a symlink, skips symlinks that point outside, hard links and device nodes (reported per volume), and stops at a size and file count cap (`APP_MIGRATE_VOLUME_MAX_BYTES`, default 10 GiB, and `APP_MIGRATE_VOLUME_MAX_FILES`, default 500000). Run the copy again right before the DNS switch to catch the last changes.
- **Fallback.** Stopped containers and bind mounts are not copied through the tunnel. The Volumes step keeps the printed `rsync` commands for them.

The tunnel copy writes to the volume directory on the control plane node, so it works for apps placed on that node. Apps placed on another node use the `rsync` commands.

## Harden the old host {#hardening-the-old-host-optional}

Whoever holds the SSH key has the same power as the SSH user on the old host. The Docker socket is root equivalent, so holding the key means root on that host. The allowlist protects what this control plane sends, not the host from the key.

Use a key made for this move and remove it from `authorized_keys` when you finish. If you want sshd to restrict the key to the socket, a line like this is worth trying:

```text
restrict,permitopen="/var/run/docker.sock" ssh-ed25519 AAAA... levelrail-migration
```

`restrict` turns off everything not re-enabled, and `permitopen` limits what the key may forward to. How `permitopen` behaves for Unix sockets (`direct-streamlocal`) varies between OpenSSH versions and this has not been verified against a live host here. Test it: run Test connection with the restricted line in place, and loosen it if the connection is refused. A restriction that breaks the connection is safe, one that is silently ignored is not, so also confirm that the key cannot do more than you intend.

## Move an app between Levelrail instances {#moving-an-app-between-levelrail-instances}

No SSH is needed when both ends run Levelrail. Export on the old instance and import on the new one:

```sh
levelrail-cli apps export shop --out - > shop.tar
levelrail-cli apps import-bundle shop.tar --dry-run
levelrail-cli apps import-bundle shop.tar
```

The bundle holds plain compose and an env template. Secret values never travel: the import lists their names, you set them on the new instance, then run `apps start shop`. Volume data is not in the bundle; copy it with the volume export and import routes.

## SSH import API

| Route | Purpose |
| --- | --- |
| `POST /api/v1/migration/apps/ssh/host-keys` | Read the host keys a server presents, without logging in |
| `POST /api/v1/migration/apps/ssh/test` | Log in and count what an import can read |
| `POST /api/v1/migration/apps/sessions` | Create a session with `platform: "docker-ssh"` and an `ssh` object |
| `POST /api/v1/migration/apps/sessions/{id}/volumes/copy` | Start the tunnel volume copy, then poll the same path with GET |

All of them need the `write:sensitive` ability (or root) except the GET status. The `ssh` object takes `host`, `port`, `user`, `private_key`, `passphrase`, `password`, `host_key_fingerprint`, `insecure_host_key` and `socket_path`. Secrets are accepted in the request body only and are never echoed.

## Port takeover {#port-takeover}

The takeover is root only. `import takeover plan` and `run --dry-run` change nothing. Add `--json` to any takeover command for machine output, and `--accept-unmanaged` to accept that domains the old proxy serves, and Levelrail does not manage, go offline. For nginx or Caddy as the old proxy, Levelrail only saves configuration snippets for you to apply, it never loads them. A Docker restart policy of `always` on the old proxy would start it again after a reboot, so set `unless-stopped`.

### What the run does

1. **Records the way back.** The previous listen addresses, TLS settings and the names of the containers it will stop are stored in the control plane database. No secrets are stored.
2. **Stops the old proxy** through the Docker Engine API. The container is stopped, not removed. Nothing else on the old platform is touched.
3. **Switches TLS to this server.** The setting that says a proxy in front terminates TLS is turned off, so the ingress serves HTTPS and requests certificates.
4. **Stores the new listen addresses** `:80` and `:443` in the database. The control plane reads them at start and they win over `APP_INGRESS_HTTP_ADDR`, `APP_INGRESS_HTTPS_ADDR` and systemd socket activation. The systemd drop-in is not edited: the control plane never writes host files, so the drop-in values stay as the baseline rollback returns to.
5. **Restarts the control plane** once, using the same supervised restart as the dashboard restart button.
6. **Verifies each domain** from the control plane over real HTTPS on its own listener, with the domain as SNI and Host header. A domain passes only with a trusted certificate and the reply that only this ingress can give, so an old proxy that came back and answers instead is caught.

### The verification window

If verification has not succeeded for every domain within the window, the run rolls back by itself. The default is 5 minutes. If the control plane restarts again before verification finishes (a crash on bind counts), the next start rolls back instead of trying again.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_TAKEOVER_WINDOW` | `5m` | How long verification may take before the automatic rollback |
| `APP_TAKEOVER_VERIFY_INTERVAL` | `10s` | Pause between verification passes |
| `APP_TAKEOVER_MIN_DISK_GB` | `2` | Free disk below which the preflight blocks |
| `APP_TAKEOVER_MIN_MEMORY_MB` | `256` | Total memory below which the preflight blocks |

### Takeover API

| Route | Does |
| --- | --- |
| `GET /api/v1/migration/takeover/plan` | Preflight and plan, plus the latest run |
| `POST /api/v1/migration/takeover/runs` | `{}` is a dry run; `{"confirm": true}` starts a run |
| `GET /api/v1/migration/takeover/runs` | Run history |
| `GET /api/v1/migration/takeover/runs/{run}` | One run with its steps and per-domain results |
| `POST /api/v1/migration/takeover/runs/{run}/rollback` | Undo it |

All five need the root ability. Repeating `POST .../runs` while a run is in flight or done returns that run instead of starting another.
