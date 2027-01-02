---
title: "Compose apps"
description: "Deploy a Docker Compose file as one app and manage it: per-service status and start order, rollback to an earlier file, teardown, and installable templates."
"og:url": "https://docs.levelrail.com/compose-apps"
---

A compose app is one app built from a Docker Compose file. Every service in the file becomes a member service of the app with its own containers, logs, metrics and status. All of them share a private network where they reach each other by service name. The reconciler handles each service on its own: a broken service never blocks a sibling that does not depend on it, and a container you kill by hand comes back on the next pass.

You can deploy a compose app four ways.

<Tabs>
<Tab title="Dashboard">

Open **New resource**, pick **Docker Compose**, then paste or upload the file. A preview lists every service, port, domain, volume and env var before anything is deployed.

</Tab>
<Tab title="CLI">

Run `levelrail-cli compose deploy <app> -f compose.yaml`.

</Tab>
<Tab title="Local folder">

Run `levelrail-cli compose deploy <app> --dir .` in the project folder. Services with `build:` are built on the server. See [Deploy a compose project from a local folder](#deploy-a-compose-project-from-a-local-folder).

</Tab>
<Tab title="Template">

Open a template page and fill in its settings, or run `levelrail-cli templates install <id>`.

</Tab>
</Tabs>

<Note>
A pasted compose file uses pre-built images. To build services with `build:` or use files next to the compose file, [send the project folder](#deploy-a-compose-project-from-a-local-folder) or [connect the app to its git repository](#deploy-a-compose-app-from-a-git-repository).
</Note>

## Deploy a stack

```yaml
services:
  db:
    image: postgres:16-alpine
    environment:
      POSTGRES_PASSWORD: ${SERVICE_PASSWORD_DB}
    volumes:
      - pgdata:/var/lib/postgresql/data
  api:
    image: ghcr.io/acme/api:1.4.2
    ports: ["8080"]
    environment:
      DATABASE_URL: postgres://postgres:${SERVICE_PASSWORD_DB}@db:5432/postgres
    depends_on:
      db:
        condition: service_healthy
  web:
    image: ghcr.io/acme/web:1.4.2
    ports: ["3000"]
    depends_on: [api]
x-levelrail-domains:
  web: shop.example.com
```

```bash
levelrail-cli compose preview -f compose.yaml      # check it, nothing is saved
levelrail-cli compose deploy shop -f compose.yaml  # deploy as app "shop"
levelrail-cli compose status shop                  # per-service status
```

A file that uses `${DB_PASSWORD:?}` needs that value on its first deploy. Put `DB_PASSWORD=...` in a file and add `--env-file FILE` to `compose deploy` or `apps deploy-compose`. Over the API, send JSON with `compose_yaml` and `variables`. The values fill the `${VAR}` forms in that deploy, and win over a plain env value the app already has. Send the file again on a later deploy when no service has an env var with that same name. A deploy held for approval keeps the values it was sent with. Use a generated `SERVICE_PASSWORD_*` value or an app secret when the value must be stored encrypted.

To check a change to a stack that already exists, run `levelrail-cli compose preview -f compose.yaml --app shop` (API: `?app=shop`). The preview then follows redeploy rules: a network the file uses but does not declare is tolerated, as it is when you deploy over that stack. It needs `deploy` access to the app, and nothing is saved. An app with no compose services is previewed as a new stack.

Each deploy is saved as a numbered revision. Deploying the same app name again updates the stack in place. Services whose config changed are recreated, and services the new file no longer declares are removed.

The dashboard wizard asks for any required values the file needs before deploying. If the stack name is already taken, it warns that deploying replaces the existing services and offers **Update stack** or another name. A refused published port offers a free one.

### What each key does

| Compose key | Behavior |
| --- | --- |
| `image` | Required. `build:` is rejected in a pasted file; send the project folder or connect a git repository for that. |
| `ports` | The first container port is the one ingress routes to. A TCP host port is never published from compose. A UDP entry, `HOST:CONTAINER/udp` in short form or `protocol: udp` in long form, is published directly on the host (local node only), and TCP and UDP on the same number are separate ports. See [UDP published ports](/udp-ports). |
| `x-levelrail-domains` | Maps a service to a domain. HTTPS is issued automatically once DNS points at the server. |
| `volumes` | Named volumes become Docker volumes scoped to the app and service. A named volume is per service by default. Mark a top-level volume `x-levelrail-shared: true` and every service of the app that lists it mounts one shared volume, as in Docker Compose, with `:ro` honored. The first service by name owns it. Replicated services and services pinned to different nodes keep a separate volume each (a warning names the second case). Unmarked volumes keep their existing per-service names, even when several services list them. An absolute host path is a bind mount and needs the `root` ability, for example `- /srv/cfg:/usr/share/nginx/html:ro` (read-only). Bind mounts work through `apps deploy-compose <name> --file`; `apps create --file` takes named volumes only. |
| `environment` | Literal values are stored as config. `${SERVICE_PASSWORD_X}` and the other generated kinds are created once, encrypted, and injected when the container is created. |
| `x-levelrail-strategy`, `x-levelrail-strategy-reason` | Per service: `recreate`, `rolling` or `blue-green` (the default). Use `recreate` for an app that locks its state volume (a database, for example), since the old container must stop first. Without it, a service keeps the start-first overlap unless it runs one replica with a writable volume or bind mount, or publishes a fixed host port or a stream, in which case the old container is stopped first automatically. Set `x-levelrail-volume-overlap: true` on a service that only keeps uploads or cache on its volume to keep the overlap (never on a database or broker); the instance default is the `deploy.stop_first_default` setting. That means brief downtime on each deploy; a failed readiness check still rolls back to the previous image. The reason is shown next to the strategy in the app's Deploy settings and in `apps get`. |
| `depends_on` | A dependent service is created only after its dependency's container runs (or already ran and exited 0). With `condition: service_healthy`, it also waits until the dependency passes its readiness check. With `condition: service_completed_successfully`, it waits until the dependency exits with code 0; a nonzero exit blocks it with a `DependencyFailed` reason. |
| `restart` | Only an explicit `restart: "no"` or `restart: on-failure` (also `on-failure:N`, N a non-negative integer that is accepted and ignored: there is no retry cap) makes a service run to completion, for a migration, init or seed container. Exit code 0 marks it `Completed`: it is not restarted, and its first deploy succeeds once it exits 0 (and fails on a nonzero exit). A long run is never stopped: past `APP_DEPLOY_ONESHOT_TIMEOUT` (default `30m`, or the service's own ready timeout) it reports `CompletionTimeout` and keeps running, and the deploy shows as failed with that reason until the service exits 0, when it flips back to done. A nonzero exit is restarted with crash backoff, as for any service. Any other value (for example `on-failure:abc` or `on-failure:-1`) gets a warning and is ignored. An unset `restart`, `always` and `unless-stopped` keep the default: the reconciler keeps the service running and restarts it after any exit. |
| `healthcheck` | An HTTP check (`curl` or `wget` against localhost) becomes an HTTP readiness probe. Any other command runs inside the container as an exec probe. |
| `x-levelrail-healthcheck` | Per service: a readiness probe the platform runs from outside the container against its published port, for images with no shell, `curl` or `wget` (built `FROM scratch` or distroless). It replaces `healthcheck:` here, so a file can keep `healthcheck:` for plain Compose. Fields: `kind` (`http` or `tcp`, required), `path` (http only, default `/`), `port` (must be the first TCP port, the default), `interval`, `timeout`, `retries`, `start_period`, `expect_status` (http only, for example `200-399`), `headers` (http only, extra request headers; credentials are refused). Unset durations use `APP_PROBE_DEFAULT_INTERVAL` and `APP_PROBE_DEFAULT_TIMEOUT`. Redirects are never followed, the response body is not kept, and no credentials or environment values are sent. The deploy timeline notes the probe kind and its readiness result. |
| `profiles` | A service with `profiles:` only deploys when one of its profiles is enabled with `--profile-name` (or `?profiles=` on the API). |
| `deploy.replicas`, `deploy.resources.reservations.devices` | Replica count and GPU reservations. Other Swarm keys are rejected. |
| `mem_limit`, `cpus`, `deploy.resources.limits.memory`, `deploy.resources.limits.cpus` | Hard memory and CPU caps for the service (`512m`, `1g`, `0.5`). The shorthand wins when both are set. |
| `shm_size` | Size of `/dev/shm` (`1gb`, `256m`), for Chromium based apps that crash with Docker's 64 MB default. Changing it recreates the container. |
| `ulimits`, `init`, `extra_hosts`, `dns`, `sysctls`, `pids_limit`, `tmpfs`, `cap_drop`, `read_only`, `stop_grace_period` | Applied to the container, using the same allowlist as the `runtime:` block of an app spec. `stop_grace_period` sets the stop timeout; a value that does not parse as a duration is skipped with a warning. An invalid `cap_drop` or `read_only` fails the deploy, so a hardening setting is never dropped silently. Without `pids_limit`, the container gets the platform default (`APP_CONTAINER_PIDS_LIMIT`, 4096). Bounds come from the `runtime.*` runtime settings. A change recreates the container. See [Runtime options](/runtime-options) for each key and its allowed values. |
| `networks` | A network with a subnet, an alias or a fixed address is created for the app and joined. Every service also stays on the shared app network. See [Networks](#networks). |

A redeploy of a file that sets no memory or CPU cap for a service keeps the cap the service already has, so removing the key from the file does not lift it. Change or clear it on the service itself.

Values that are not finite, round to zero, are negative or exceed the cap are rejected at deploy time with the service and key named. Set `APP_COMPOSE_MAX_MEMORY_BYTES` and `APP_COMPOSE_MAX_CPUS` on the control plane to lower the cap; unset keeps only the built-in overflow guard. `shm_size` is capped at 2 GiB by default; set `APP_COMPOSE_MAX_SHM_BYTES` (bytes) to raise or lower it. A service with `shm_size` and no memory limit counts its `/dev/shm` size against the project memory quota, since that memory comes from the host.

### Keys that are ignored

A key outside the table above does not stop the deploy, but it is never dropped silently. Every ignored key is reported as a warning that names the service, the key and what to do instead. `levelrail-cli apps deploy-compose` prints each one with the file path, `compose preview` and `apps validate` list them, and the deploy API returns them in `notices` (level `warning`).

The warning has one fixed shape, with `top-level` in place of the service name for a top-level key:

```text
service "web": container_name: is not supported and was ignored; the custom name is not applied; containers are named <app>-<service> and other services reach this one by its service key, so use that as the hostname
```

A key with no specific advice gets `remove it, or bake the setting into the image; it has no effect on how this service runs`.

### env_file and extends

`env_file` (a path, a list, or `{path, required}` entries) is read only for git deploys: `build.type: compose`, and a compose app connected to its repository (which skips a missing file with a note). Paths are relative to the compose file's directory and must stay inside the repository: absolute paths, `..` escapes and symlinks leaving the checkout are rejected, as is a file larger than `APP_COMPOSE_MAX_ENV_FILE_BYTES` (default 256 KiB; the variable can only lower it). A missing file is an error naming the service and path, unless the entry has `required: false`. Files apply in order, later files win, and `environment:` overrides them all. Lines are `KEY=VALUE` with optional `export`, `#` comments and single or double quotes. Values are used as written, with no `${VAR}` expansion, the same as `environment:` in a git deploy. Error messages carry line numbers, never values.

`extends: {service: name}`, or the short form `extends: name`, pointing at a service in the same file is merged before the file is read. `command` and `entrypoint` are replaced, `environment` and `labels` merge by key, `ports`, `expose` and `env_file` are concatenated, `volumes` merge by mount path, other maps merge deeply, and `depends_on`, `links` and `volumes_from` are not inherited. A missing parent or a cycle is an error. `extends` with `file:` is still ignored with a warning.

### Supported subset

These service keys are read. Everything else is ignored with a warning, or rejected (see below). The list comes from the parser in `internal/compose`.

| Group | Keys |
| --- | --- |
| Run | `image`, `command`, `entrypoint`, `user`, `working_dir`, `environment`, `env_file` (git deploys), `extends` (same file), `restart`, `pull_policy`, `profiles`, `labels` |
| Network and storage | `ports`, `volumes`, `networks` (`aliases`, `ipv4_address`) |
| Readiness and order | `healthcheck` (`test`, `interval`, `timeout`, `retries`, `start_period`), `depends_on` |
| Resources | `mem_limit`, `cpus`, `shm_size`, `deploy` (`replicas`, `resources.limits`, `resources.reservations.devices`) |
| Runtime | `ulimits`, `init`, `extra_hosts`, `dns`, `sysctls`, `pids_limit`, `tmpfs`, `cap_drop`, `read_only`, `stop_grace_period`; see [Runtime options](/runtime-options) |
| Levelrail extensions | `x-levelrail-domains`, `x-levelrail-strategy`, `x-levelrail-strategy-reason`, `x-levelrail-healthcheck`, `x-levelrail-published-ports`, `x-levelrail-volume-overlap`, `x-levelrail-shared` (on a top-level volume) |
| Top level | `services`, `version`, `networks` (`driver: bridge`, `ipam.config` with one `subnet` and `gateway`), `volumes` (names only) |

`build`, `secrets`, `configs` and the host access keys listed under "What is rejected" are parsed only so they can be refused or redirected with a clear message. They are not supported. `SERVICE_FQDN_*`, `SERVICE_URL_*` and `SERVICE_PASSWORD_*` style variables from imported templates are rewritten into literal values or generated secrets before the file is parsed.

The ignored keys people paste most, and the fix for each:

| Key | Fix |
| --- | --- |
| `env_file` | Read for git deploys (`build.type: compose`), then overridden by `environment:`. In a pasted file it is not read: move the values into `environment:` or the app's env vars. |
| `extends` | Same-file `extends: {service: name}` is merged. Only `extends` with `file:` is ignored: inline those keys. |
| `container_name` | Not applied. Containers are named `<app>-<service>`; other services reach this one by its service key. |

More ignored keys and their alternatives:

| Ignored key | Instead |
| --- | --- |
| `extends` with `file:` | Inline the keys from the other file. |
| `env_file` in a pasted file | Move the values into `environment:` or the app's env vars. |
| `container_name`, `hostname`, `links` | Not applied or needed: containers are named `<app>-<service>` and services reach each other by name. |
| `expose` | Add `ports:` for the port ingress should route to. |
| `deploy.resources.reservations.cpus` | Only limits are applied. |
| Top-level `volumes:` options, `name:` | Named volumes are always created for the app. |
| `healthcheck.disable`, `healthcheck.start_interval`, `depends_on.restart`, `depends_on.required`, long-form `ports` `host_ip`, long-form `volumes` `bind` or `tmpfs` | Remove them. |

`x-` extension fields are ignored by design, as the Compose spec allows. Anchors and merge keys (`<<: *common`) are resolved before keys are checked.

`stop_signal`, `tty`, `stdin_open`, `logging` (file size limits), `mem_reservation`, `cpu_shares` and `cpuset` are applied. All but `cpuset` work on the local server only.

Secrets and configs from `environment`, `file` or `external` are asked for at deploy (`--var NAME=value`, named `SECRET_<NAME>` or `CONFIG_<NAME>` for file and external) and mounted as secret files.

### Networks

Give a network a subnet when a service needs a fixed address, or when an app must keep an address range it already uses:

```yaml
services:
  web:
    image: nginx:1.29
    networks:
      lan:
        ipv4_address: 172.28.5.10
        aliases: [front]
  api:
    image: ghcr.io/acme/api:1
    networks: [lan]
networks:
  lan:
    ipam:
      config:
        - subnet: 172.28.5.0/24
```

- Services keep reaching each other by service name, whatever networks they list. Declared networks add addresses and aliases. They do not isolate services of the same app.
- A network a service lists must be declared under the top level `networks`, or the deploy is refused. `default` needs no declaration.
- A network that only has a name (no subnet, alias or fixed address) is not created, because the app network already covers it. `external: true` networks are never joined, and an alias or address on one is refused.
- Each network belongs to one app, under a generated Docker name, so two apps can both declare `lan`. It is removed when the app is deleted and nothing uses it.
- The subnet must be a private IPv4 range between `/20` and `/29`. `APP_RUNTIME_NETWORK_MIN_PREFIX` changes the `/20` limit. It is refused if it overlaps another Docker network, a network of the server, the range Levelrail assigns app networks from or the private network between servers (`APP_MESH_CIDR`).
- A preview or a clone keeps the aliases but gets no subnet or fixed address, because the source app holds them. To give a clone fixed addresses, set a different subnet in its own file.
- When you change a subnet, the old network is removed once no container needs it. If the new range overlaps the old one, or only the gateway changes, stop the app first: the change is refused while a container uses the old network, and the app keeps running.
- A service with `ipv4_address` runs one replica, and a deploy stops the old container before it starts the new one. Pick an address away from the start of the range, where Docker gives out addresses to the other services.
- Worker processes and scheduled jobs do not get the fixed address or the aliases.
- Values must be literal: `${VAR}` is not filled in under `networks`. A git deploy (`build.type: compose`) does not carry these network settings and warns about them.
- These settings work on the control plane server only. On another server the deploy is refused with a message that says so.

To see what is in place, open the app's Network tab (Declared networks), run `levelrail-cli apps networks <app>`, or call `GET /api/v1/apps/{name}/networks`. Each service shows the subnet, aliases and address it asked for, what its running containers joined, and why a release is blocked if it is. Every member service of a compose app is listed under its own name.

### What is rejected

These keys widen a container's access to the host, so a compose file that sets any of them is rejected with a clear error. The rule name in brackets matches the Docker socket guard ([Docker access](/docker-access)):

- `privileged: true` [privileged]
- `network_mode: host` [network_host], and `network_mode: service:...` or `container:...`
- `pid`, `ipc`, `uts`, `userns_mode` or `cgroup` set to `host`
- `cap_add` (so no `NET_ADMIN` yet, see [UDP published ports](/udp-ports#not-yet)), `devices`, `volumes_from`, and `security_opt` (except `no-new-privileges`)
- a network `driver` other than `bridge`, network `driver_opts`, and `ipam` keys other than one IPv4 `subnet` and `gateway`
- a bind mount of the Docker socket (`docker.sock`, `podman.sock` or `containerd.sock`) from any path, plus system paths such as `/`, `/etc` and `/var/lib/docker`
- `secrets:` and `configs:` entries with no `content`, `environment`, `file` or `external` source

## Choose what happens to each port

A compose file often publishes ports that should not be open, such as a database. Before you deploy, you can say what happens to each declared port:

| Choice | Result |
| --- | --- |
| `domain` | The port gets a domain and is served through ingress. TCP only. |
| `keep` | The port is published on a host port. It is `private` (reachable from the server only) unless you pick `public`. |
| `skip` | The port is not published and gets no domain. |
| `file` | The port takes what the compose file says now. |

Publishing on the local network only (`lan`) is not available yet and is refused. Choosing `public` needs the `write-sensitive` ability. An AI agent or a token link cannot open a port to the network, and gets a 403 even for a public port that is already open: leave that port out of the answers.

Your answers are written to the services, and later deploys keep them unless the file changes that port. Named volumes are created empty: copy your data before you switch traffic.

The preview answers with a verdict: `ok`, `choice` (something for you to decide) or `blocked` (a deploy would refuse). Each item says what is wrong and how to fix it. It also lists access rules and logins from proxy labels that will not carry over.

<Tabs>
<Tab title="Dashboard">

When you paste a file under **New resource**, **Docker Compose**, the preview shows the verdict, each problem with buttons for its fixes, and one row per port: **As in the file**, **Domain**, **Keep the port** or **Skip**. A suggested choice applies only when you press **Use suggestion** or pick it yourself. Choosing **Public** asks you to confirm. **Deploy** is disabled while the verdict is blocked. Editing the compose file of an existing app shows the same report when you review the change.

To change port choices later, open the app's compose stack panel and press **Port choices**, then **Save and redeploy**. The dialog lists the ports that are published or routed now. A skipped port is not listed: bring it back with `levelrail-cli compose choices <app> --port <service>:<port>=file`.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli compose preview -f compose.yaml --app shop
levelrail-cli compose deploy shop -f compose.yaml --port db:5432=skip --port web:3000=domain:shop.example.com
levelrail-cli compose choices shop                        # show current choices
levelrail-cli compose choices shop --port db:5432=file    # change them and redeploy
```

`--port` takes `service:port[/udp]=` followed by `domain[:NAME]`, `keep:HOST[:private|public]`, `skip` or `file`. `--choices FILE` reads the same choices as JSON. On a terminal, `compose deploy` asks about open items; press Enter to leave one as it is, or pass `--yes` to skip the questions. `--port` and `--choices` do not work with `--dir`: deploy the folder first, then use `compose choices`.

</Tab>
<Tab title="API">

`POST /api/v1/compose/preview` takes the raw file, or JSON with `compose_yaml`, `choices`, `app` and `variables`. `PUT /api/v1/apps/{name}/compose/choices` applies the choices you send and redeploys. `GET` on the same path returns what the services publish and route now, so skipped ports are not in it.

```json
{"choices": [{"service": "db", "container_port": 5432, "protocol": "tcp", "mode": "skip"}]}
```

</Tab>
<Tab title="AI tools">

The [MCP server](/ai-assistant) has `preview_compose`, `get_compose_choices`, `set_compose_choices` (needs `confirm=true`) and a `choices` field on `deploy_compose`. These tools refuse `public` and `lan` ports, so a person makes that choice in the dashboard, the CLI or the API.

</Tab>
</Tabs>

## Models

A top-level `models:` entry that a service lists (short or long form) is attached to that service when the file is deployed. The entry is matched by its `model:` reference, or by its key, against the models already on the server. Nothing is downloaded: an unmatched model is reported in the deploy notices and the deploy continues.

The service gets `<KEY>_BASE_URL`, `<KEY>_NAME` and `<KEY>_API_KEY` (see [Attaching a model to an app](ai-models.md#attaching-a-model-to-an-app)). `endpoint_var` and `model_var` do not rename them, the notices say which variable to read. Attaching needs `write:sensitive` on the app and on the model. Previews get no model.

The compose preview says what would be attached, or why not, before anything is deployed. A key that is not declared with a `model:` reference is not attached, and `context_size` and `runtime_flags` are reported as not applied. A git push deploy keeps existing attachments but adds none, since it has no signed-in user.

## Compose doctor

The preview also lists findings: the problems in a file, each with a code, the service, and the fixes you can choose from. The codes are `no_services`, `build`, `missing_image`, `bind_mount`, `unnamed_volume`, `unsupported_deploy` and `host_access`. A finding marked as blocking stops the deploy. Messages never quote environment values, and services skipped by profiles are left out.

The dashboard shows findings in the preview. From the CLI:

```bash
levelrail-cli compose doctor compose.yaml
levelrail-cli compose doctor compose.yaml --profile-name debug --json
```

The command exits with the validation error code when the file is invalid or a finding blocks the deploy. It changes nothing and does not apply a fix. The API returns the same list as `findings` from `POST /api/v1/compose/preview`.

## Who can change an app with bind mounts

Only the `root` ability can choose what an app with host mounts runs: its image, command, hooks, exec probes, and variables such as `NODE_OPTIONS`, `PATH` or `LD_PRELOAD`, whether set on the app or on a shared environment, project or organization it reads. This also covers moving the app into a project or environment that already holds such a variable, and existing scheduled deploys and auto-promotes set up without that ability.

## Bind mounts on an external disk

If a bind mount points at an external disk and the disk is not mounted, Docker creates an empty folder and the app writes into it. In a compose file, list the host paths on the service with `x-levelrail-require-mount: [/mnt/disk/data]` (each entry must be a bind mount host path of that service). In an app spec, set `requireMount: true` on the `hostPath` volume. The app then refuses to start with `path X is not a mounted disk, mount it or turn off require_mount`, and the same alert appears if the disk is unmounted later (a running app is not stopped). The check is Linux only. It reads the host's mount table through PID 1 and checks every part of the path for symlinks, so a link anywhere in the path fails the check. If Levelrail runs with its own private mount view (the systemd unit's private `/tmp`, or inside Docker) and the host table cannot be read, the app is held back with a message instead of guessing. Apps placed on a remote node are not checked and show a `BindMountRemoteNodeUnchecked` condition.

## Status and per-service control

`levelrail-cli compose status <app>` and the **Compose stack** card on the app's **Services** tab show:

- One phase for the stack:
  - `running`: every service is ready.
  - `progressing`: something is still starting or waiting.
  - `degraded`: at least one service is failing.
  - `failed`: every service is failing.
  - `stopped`
- Each service's ready state with the reconciler's reason, for example `WaitingForDependency`, `WaitingForDependencyHealthy` or `CreateFailed`, plus its message.

Logs and metrics stay per service. Each member is a normal app, named `<app>-<service>`, with all the usual app pages. In the dashboard, the Logs tab of a multi-service app shows a Service selector that opens the logs of another member service.

```bash
levelrail-cli compose logs shop                    # recent lines from every service, merged
levelrail-cli compose logs shop --service api -f   # follow one service
levelrail-cli compose redeploy shop                # recreate every service
levelrail-cli compose redeploy shop --service api  # recreate one
```

Restart, stop, start or read the logs of one service without touching the rest of the stack. The service key is the name used in the compose file, and an unknown key returns 404.

```bash
curl -X POST  $URL/api/v1/apps/shop/compose/services/api/restart -H "Authorization: Bearer $TOKEN"
curl -X POST  $URL/api/v1/apps/shop/compose/services/api/stop    -H "Authorization: Bearer $TOKEN"
curl -X POST  $URL/api/v1/apps/shop/compose/services/api/start   -H "Authorization: Bearer $TOKEN"
curl          $URL/api/v1/apps/shop/compose/services/api/logs    -H "Authorization: Bearer $TOKEN"
```

Restart, stop and start need deploy access to the app. Logs need read access.

## Rollback

Every deploy records the compose file it used. Rolling back re-applies an earlier file through the normal deploy path and saves the result as a new revision, so you can roll forward again later. Generated passwords are stored per app, not per revision, so an older file still uses the same database password that the data in its volumes expects.

```bash
levelrail-cli compose revisions shop
levelrail-cli compose rollback shop                # back to the revision before the latest
levelrail-cli compose rollback shop --revision 2
```

## Tear down

```bash
levelrail-cli compose down shop            # removes services and containers, keeps volumes
levelrail-cli compose down shop --volumes  # also deletes the stack's named volumes
```

By default, named volumes and generated secrets are kept. Deploying the same app name again picks up the old data. `--volumes` deletes the data for good and needs the `write-sensitive` ability.

## Templates

A template is a directory under `internal/catalog/manifests/<id>/` with a `template.yaml` and a compose file:

```yaml
id: wikijs
name: Wiki.js
description: A modern wiki backed by Postgres.
icon: book
category: Productivity
documentation_url: https://docs.requarks.io
recommended_memory_bytes: 536870912
env:
  - key: DB_PASSWORD
    label: Database password
    generate: password     # password, user, hex or base64
    length: 32
    secret: true
  - key: ADMIN_EMAIL
    required: true         # the installer must supply it
domains:
  - service: wiki
    port: 3000
healthcheck:
  service: wiki
  port: 3000
  path: /healthz
```

The compose file refers to each setting as `${KEY}`. When a template is installed, each setting gets the value the operator supplied, a generated secret (stored encrypted and reused on every redeploy), or the default.

Values are inserted into parsed YAML values, never into the raw text, so a value cannot change the structure of the file. A template whose settings and `${KEY}` uses do not match fails to load. One that fails the compose rules above also fails to load.

```bash
levelrail-cli templates get wikijs
levelrail-cli templates install wikijs --name wiki --domain wiki=wiki.example.com
levelrail-cli templates install redmine --env SECRET_KEY_BASE=... --name tracker
levelrail-cli templates install wikijs --name wiki --project <project-id>
levelrail-cli templates install wikijs --name wiki --protect --dry-run
levelrail-cli templates install wikijs --name wiki --protect --backup-target <target-id>
```

`--protect` (API: a `protect` block with `target_id`, `schedule`, `retain`, `retain_days`) schedules backups for the stack's volumes and database services after the install. `--dry-run` (API: `POST .../install/plan`) lists them and changes nothing. Scheduling needs the same `write-sensitive` access as setting a schedule directly, each item is reported on its own, and a failed item never removes the installed app. A target on local disk is labelled as such.

`--project ID` groups the installed services under that project. Without it, the project currently selected in the dashboard's project switcher is used. An unknown project id is refused with `400`. The dashboard's install form has a project picker for the same choice, and the API takes `project_id` in the install request.

The dashboard's template page shows the same form: one field per setting, generated values listed but not asked for, and one optional domain per service.

Four templates ship in this format today: Wiki.js, Redmine, One-Time Secret and PairDrop. Each one is installed on real Docker by the live test suite (`TestComposeTemplates_Live`). The rest of the catalog uses the older single compose body format and still deploys the same way.

### Upgrading installs that now share a volume

The `sitewatcher`, `argilla`, `authentik`, `automatisch`, `openproject` and `sure` templates now mark one volume `x-levelrail-shared: true`. Older installs keep one volume per service until the app's compose file carries the marker. Once it does (a manual redeploy, or a later template upgrade that has other changes), every listed service mounts the owner's volume, which belongs to the first service by name. The other volumes stay on disk, unmounted.

| Template | Winning volume | Left behind | Move before redeploying |
| --- | --- | --- | --- |
| `sitewatcher` | `app-<app>-web-sitewatcher_data` | `worker` | Nothing. The web database wins; do not copy the worker database over it. |
| `argilla` | `app-<app>-argilla-argilla_data` | `worker` | Files that exist only in the worker volume. |
| `authentik` | `app-<app>-authentik-authentik_media` | `worker` | Files that exist only in the worker volume. |
| `automatisch` | `app-<app>-automatisch-storage` | `worker` | Files that exist only in the worker volume. |
| `sure` | `app-<app>-web-sure_app_storage` | `worker` | Files that exist only in the worker volume. |
| `openproject` | `app-<app>-cron-opdata` | `web`, `seeder`, `worker` | **Required.** Uploads are in the `web` volume and the winner is the `cron` volume. |

1. Back up the app's volumes.
2. Stop the services that use the volume, for example `levelrail-cli apps stop <app>-web`.
3. On the node that runs the app, copy the data. For `openproject`, where `web` must overwrite:

   ```bash
   docker run --rm -v app-<app>-web-opdata:/from:ro -v app-<app>-cron-opdata:/to alpine cp -a /from/. /to/
   ```

   For files missing from the other winning volumes, mount the left behind volume as `/from`, the winner as `/to`, and use `cp -an` so existing files are kept.
4. Add the marker to the app's compose file, redeploy it, and start any service that is still stopped.
5. Remove the old volumes only after you have checked the data.

### Checking a batch of compose files

`go run ./scripts/validate-templates` checks every manifest. Add `-compose-dir <dir>` to also check a directory of plain compose files against the same rules a real deploy uses. Use this to triage a large catalog before converting entries to manifests. It prints one line per file with the first reason it was rejected. Add `-json` for machine-readable output and `-strict` to fail on any rejected file.

## Pull request previews

When a compose app has pull request previews on, every service in the preview gets `PR_NUMBER` and `PREVIEW_PR_NUMBER` (the pull request number), `PREVIEW_BRANCH`, and `PREVIEW_URL` (only on the service that carries the preview domain, and only when a domain was assigned). Use them in your own env or entrypoint, for example to name a preview database. A `PR_NUMBER` your app already defines is kept.


## Env vars per service

Every compose service is a member app named `<app>-<service>`, and its env belongs to that member only. A variable reaches exactly the services that declare it, and nothing is copied to siblings. To set a value for one service, address its member app:

```bash
levelrail-cli env set blog-db POSTGRES_USER=blog
levelrail-cli apps env export blog-db
```

Effective env of one service, lowest to highest precedence: the `environment:` block in the compose file, then env set on the member app, then branch or pull request overrides on that member for previews. Generated secrets are encrypted per member and masked when listed. To give several services the same value, set it on each member.

## Scheduled commands in a service

A schedule runs a command inside one service's running container, through the same exec path as the console, so console exec must be on for that service (`PUT /api/v1/apps/<app>-<service>/exec-access`).

```bash
levelrail-cli compose schedules add shop web --schedule "0 3 * * *" --name nightly-report -- php artisan report:send
levelrail-cli compose schedules run shop web nightly-report
levelrail-cli compose schedules runs shop web nightly-report
```

- Every run is kept in history with its trigger, status, exit code, duration and the tail of its output. How many bytes of output a run keeps is the `scheduled_tasks.max_output_bytes` runtime setting, and how many runs are kept is `scheduled_tasks.history_keep`. Output is shown only to callers with `read_sensitive`.
- A scheduled tick is skipped and recorded as `skipped_freeze` while a deploy freeze covers the service, the stack or everything. Run now still works during a freeze. A global freeze pauses compose service schedules only, not plain app jobs, and a freeze skip sends no heartbeat monitor ping.
- Creating, running and pausing a schedule need access to both the stack and that service. An unknown stack, an unknown service and one you cannot read all answer `404 app not found`.
- The stack page shows every schedule in the Schedules card, with its last and next run time, run now and the last runs of each. After a failed run the card also shows that run's output.
- API: `GET /api/v1/apps/{name}/compose/schedules` lists them all; `/api/v1/apps/{name}/compose/services/{service}/schedules` takes `POST`, and `/{id}` takes `GET`, `DELETE`, `POST /run`, `POST /enable`, `POST /disable` and `GET /runs`.

## Troubleshooting

<AccordionGroup>
<Accordion title="Compose file was rejected as invalid">

**Likely cause:** The compose file uses keys that are not allowed (privileged, cap_add, host networking, bind mounts of docker.sock, etc.), or it has syntax errors.

**How to confirm:** Run `levelrail-cli compose preview -f compose.yaml`. The preview will show which keys are rejected and why.

**Fix:** Remove the rejected keys from the compose file. Common issues: privileged mode, cap_add, bind mounts to /var/run/docker.sock, and host networking are all refused for security. Update the file and try again.

</Accordion>
<Accordion title="Service is not starting or is stuck waiting">

**Likely cause:** A dependency is not healthy, or the service itself has a startup issue.

**How to confirm:** Run `levelrail-cli compose status <app>` and look for the per-service status. Check `depends_on` and `service_healthy` conditions in the compose file.

**Fix:** Check the service logs with `levelrail-cli compose logs <app> --service <service> -f`. If a dependency is not healthy, fix that service first (check its health check). If the service itself is failing, check logs for startup errors.

</Accordion>
<Accordion title="Generated secret value is wrong or missing">

**Likely cause:** The template is missing the setting definition, or the setting is not used in the compose file with the correct variable name.

**How to confirm:** Run `levelrail-cli templates get <id>` and check the `template.yaml` for the setting definition. Look for the `${KEY}` placeholder in the compose file.

**Fix:** Make sure the setting is defined in `template.yaml` and the variable name in the compose file exactly matches the `key` field. Generated values are stored per app and reused on redeploy, so environment changes to the setting do not affect existing apps.

</Accordion>
</AccordionGroup>

### Still stuck

For help with compose files, run `levelrail-cli compose preview <name> -f compose.yaml` to see the full validation report. Check the app and service logs with `levelrail-cli compose logs <name> [--service <service>]`.

| Method | Path | Ability |
| --- | --- | --- |
| `POST` | `/api/v1/apps/{name}/compose[?profiles=a,b]` | `deploy` (plus `root` for bind mounts) |
| `POST` | `/api/v1/compose/preview[?profiles=a,b&app=name]` | `deploy` |
| `GET` | `/api/v1/apps/{name}/compose/choices` | `read` |
| `PUT` | `/api/v1/apps/{name}/compose/choices` | `deploy` (plus `write-sensitive` to open a port) |
| `GET` | `/api/v1/compose` | `read` |
| `GET` | `/api/v1/apps/{name}/compose` | `read` |
| `GET` | `/api/v1/apps/{name}/compose/revisions[/{revision}]` | `read` |
| `POST` | `/api/v1/apps/{name}/compose/rollback` | `deploy` |
| `POST` | `/api/v1/apps/{name}/compose/redeploy` | `deploy` |
| `DELETE` | `/api/v1/apps/{name}/compose[?volumes=true]` | `write` (plus `write-sensitive` with volumes) |
| `POST` | `/api/v1/service-templates/{id}/install` | `deploy` |
| `POST` | `/api/v1/service-templates/{id}/install/plan` | `deploy` |


## Backing up a database service

Postgres, MySQL and MariaDB services in a compose app (detected by image name: `postgres`, `postgis`, `mysql`, `mariadb`) can be dumped on a cron schedule. The dump runs inside the service container with the engine's own tool (`pg_dump`, `mysqldump`, `mariadb-dump`), using the credentials already in the container's environment (`POSTGRES_USER`, `POSTGRES_DB`, `MYSQL_ROOT_PASSWORD`, `MARIADB_ROOT_PASSWORD`). The MySQL family password goes through `MYSQL_PWD`, never a command line. The dump then uses the same backup target, encryption, upload and retention as managed database backups. Dumps run on the control plane node, so the service must run there.

Schedules and run history for compose services are stored apart from managed database history. Each run is recorded with its status, size, object key and error.

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/apps/{name}/compose-db-services` | `read` (detected database services and their schedules) |
| `PUT` | `/api/v1/apps/{name}/compose-db-services/{service}/backup-schedule` | `write-sensitive` (`target_id`, `schedule`, `retain`, `retain_days`, `enabled`) |
| `DELETE` | `/api/v1/apps/{name}/compose-db-services/{service}/backup-schedule` | `write-sensitive` |
| `POST` | `/api/v1/apps/{name}/compose-db-services/{service}/backup-schedule/pause` | `write-sensitive` (keeps the schedule, the scheduler skips it; `resume` undoes it) |
| `GET` | `/api/v1/apps/{name}/compose-db-services/{service}/backups` | `read` (run history) |
| `POST` | `/api/v1/apps/{name}/compose-db-services/{service}/backups` | `write-sensitive` (run now, `target_id` optional when a schedule exists) |

In the dashboard, the **Database backups** card on the app's **Volumes** tab lists each detected database service with its engine, its schedule and what its retention settings keep. Only users with the `write-sensitive` ability can change anything. They choose a backup target, set a cron schedule, set how many backups to keep (`Keep last`) and an optional maximum age in days, pause or resume the schedule, remove it, or run a backup now. A new schedule starts with `Keep last` at 7. A value of 0 turns that limit off, and 0 for both keeps every backup. Read-only users see the schedule and the recent runs. If no backup target exists yet, the card links to Settings. The card does not appear for an app with no detected database service. There is no CLI command for these schedules yet. The card and these endpoints are built and unit tested, but not yet run against a live server.

Restore replaces a database service's live data from one succeeded backup run. It needs the `root` ability.

| Method | Path | Ability |
| --- | --- | --- |
| `POST` | `/api/v1/apps/{name}/compose-db-services/{service}/backups/{run}/restore` | `root` (`confirm`, `preview`) |

Send `{"preview": true}` first. It changes nothing and returns the run, object key, size, engine and the exact confirm phrase, which is `restore <app>/<service>`. A real restore needs `confirm` to equal that phrase, otherwise the call answers 400. Only a succeeded run can be restored (a failed or running one answers 409). Restoring into a new service (`as_new`) is not supported and answers 400.

Before it touches the database, the control plane checks the stored object against its recorded checksum, then takes a safety dump of the current data to the same backup target. If the checksum check or the safety dump fails, the restore stops and the database is left as it was. The safety dump shows up in the run history. The restore itself runs in the background and the outcome is written to the audit log as `compose_db.restore`.

In the dashboard, each succeeded run in the **Database backups** card has a **Restore** button. It opens a dialog that runs the preview, shows the engine, backup object and size, and asks you to type the confirm phrase exactly as the server returned it. The button is disabled for users without the `root` ability, with one line saying why. The dialog only reports that the restore was accepted and shows the safety dump id. Check run history and the audit log for the outcome. It has not been tried against a real database or in a browser yet.

From the CLI:

```sh
levelrail-cli apps backups services <app>                       # detected databases and schedules
levelrail-cli apps backups schedule set <app> <service> --target ID --cron "0 3 * * *"
levelrail-cli apps backups schedule clear <app> <service>       # existing backups are kept
levelrail-cli apps backups runs <app> <service>
levelrail-cli apps backups run <app> <service> --target ID      # back up now
levelrail-cli apps backups restore <app> <service> <run>        # preview, then type the phrase
levelrail-cli apps backups restore <app> <service> <run> --yes --wait  # for scripts
```

`restore --wait` blocks until the restore ends: exit 0 succeeded, 5 failed, 6 timed out (`--timeout`, default 5m; the restore keeps running on the server). It reads the outcome from the audit log, so the token needs the root ability, and it checks that before anything is replaced. If the control plane restarts during a restore no outcome is recorded and the wait times out.

Without `--yes` and without a terminal the command sends no restore request. Postgres is replayed in one transaction after the `public` schema is reset, and the commit is only sent when the whole dump streamed cleanly and still matches its recorded checksum, so a damaged or cut-off dump rolls back. MySQL and MariaDB drop and recreate the service's named database (`MYSQL_DATABASE` or `MARIADB_DATABASE`) before the replay; a service without one is refused, because a server-wide dump would rewrite the system schema and root credentials. A stream that fails midway is reported as failed, but MySQL and MariaDB cannot roll back, so the safety dump is the way back. Only one restore per service runs at a time; a second answers 409. This is built and unit tested but has not run against a real database container and bucket. To load a dump by hand instead, download the object from the backup target (decrypt it first if the target encrypts dumps) and use:

```sh
# Postgres
docker exec -i <container> sh -c 'psql -U "${POSTGRES_USER:-postgres}" "${POSTGRES_DB:-${POSTGRES_USER:-postgres}}"' < dump.sql
# MySQL or MariaDB
docker exec -i <container> sh -c 'MYSQL_PWD="${MYSQL_ROOT_PASSWORD:-$MARIADB_ROOT_PASSWORD}" mysql -uroot' < dump.sql
```
## Imported stacks

`migrate coolify` and `migrate dokploy` stage multi-service stacks from those platforms as compose apps. Imported files are treated as untrusted: they go through the same parser and host-access rules as a pasted file, so a rejected key keeps the stack blocked with the same reason, and the importer never fetches anything over the network for them. Staged files land under `--stage-dir` with owner-only permissions; deploy them with `levelrail-cli compose deploy <app> -f <path>`.

## Deploy a compose project from a local folder

Send a project folder from your computer when it is not in a repository yet, or to try a change before you push it. The server builds the `build:` services and deploys the stack.

```bash
levelrail-cli compose deploy shop --dir . --dry-run            # list what would be sent
levelrail-cli compose deploy shop --dir .                      # upload, build and deploy
levelrail-cli compose deploy shop --dir . -f deploy/stack.yml  # another compose file in the folder
levelrail-cli compose deploy shop --dir . --env-file values.txt --wait
```

- Without `-f`, the first of `compose.yaml`, `compose.yml`, `docker-compose.yaml` and `docker-compose.yml` is used. With `--dir`, `-f` is a path inside the folder.
- `build:`, single file mounts, `configs:` and `env_file:` work as described for [git deploys](#build-services-from-the-repository), with the same limits and the same secret scan.
- Running the command again updates the stack. Build output is streamed to your terminal and kept in the deploy's log from the second deploy on.
- Files matched by `.gitignore`, dependency folders, symbolic links and editor config are not sent.
- Env files, private keys and credential files are never sent, and no flag changes that. The command names the ones it held back, and the server refuses an upload that holds one. An `env_file:` entry that points at a held back file is skipped with a note in the log.
- Put the values for `${VAR}` in a file and pass it with `--env-file`. That file is read on your computer and is not part of the upload, whatever its name is.
- The upload is limited by the `deploy.upload_max_bytes` runtime setting, and the build and deploy by `compose.repo_deploy_timeout`. The archive is deleted when the deploy ends. At most `compose.upload_max_concurrent` folder deploys run at once, and none starts while the server is low on disk space.
- Freeze windows, the emergency lock, app protection and your access to the stack are checked again right before the new version is saved, for the stack and each of its services.
- A stack in a protected environment refuses a folder deploy. Deploy it from its git repository, so the deploy goes through approval.
- `--profile-name` and `--node` do not work with `--dir`.

The API is `POST /api/v1/apps/{name}/compose/upload` (deploy ability) with a `multipart/form-data` body: an optional `request` part with JSON (`compose_path`, `variables`), then an `archive` part with a zip or a gzip compressed tar. Send `Accept: application/x-ndjson` to get log lines while it builds. The last line has `done`, `status` and `body`, and `status` is the real result.

## Choose profiles for git deploys

A deploy from git (git push, a connected repository or **Deploy now**) starts the services without `profiles:` and those of the profiles you chose for the app. Tick them on the app's **Services** tab, or:

```
levelrail-cli git remote profiles <name>
levelrail-cli git remote profiles <name> --set debug,jobs
levelrail-cli git remote profiles <name> --clear
```

The API is `GET /api/v1/apps/{name}/compose-profiles` (read) and `PUT` on the same path with `{"profiles": ["debug"]}` (write:sensitive).

- The choice applies from the next deploy. Turning a profile off removes its services then.
- The list comes from the compose file that was deployed last. A profile added in a new commit shows up after that commit deploys once.
- A deploy waiting for approval keeps the profiles chosen when it was filed, even if you change them before it is approved.
- Approvers see the compose file, the profiles it would run and the ones running now, in the dashboard, the CLI, chat and email. Whoever last changed the profiles or the compose file path cannot approve the deploy that brings that change in.
- Folder deploys and pull request previews do not use this setting.

## Deploy a compose app from a git repository

Keep the compose file in a repository and let pushes redeploy the stack.
Deploy the stack once (paste or template), then connect its repository:

```
levelrail-cli apps git-source compose <name> --repo https://github.com/org/stack.git --branch main --path docker/compose.yml
levelrail-cli apps git-source compose-deploy <name> --wait
```

The API is `PUT /api/v1/apps/{name}/compose-source` (write:sensitive), `GET` on the same path, and `POST /api/v1/apps/{name}/compose-source/deploy`.

Deploy now answers 202 with a `deploy_id` as soon as the deploy is recorded, and applies it in the background. Follow it on the stack page, with `levelrail-cli apps deploys list <name>`, or at `GET /api/v1/apps/{name}/deploy-attempts`, where `status` and `error` carry the outcome. A second deploy of the same stack waits its turn. A deploy cut off by a control plane restart is marked failed. Pass `--wait` (API: `?wait=true`) to hold the request until the compose file is applied.

The webhook secret is shown once; rotate it, change trigger patterns or disconnect with the usual `git-source` commands.

- The file goes through the same deploy path as a pasted compose file, so every check (ports, quotas, privileged and host mounts, name ownership) applies unchanged.
- The path is relative to the repository root. `..`, absolute paths and symlinks that leave the checkout are refused. The size cap is the `compose.repo_file_max_bytes` runtime setting.
- `include:` and `extends:` from another file are refused. `build:`, `env_file:` and files from the repository work as described below.
- Only pushes to the configured branch deploy and trigger patterns apply (trigger mode push or release). A push is held when any service of the stack is in a protected environment or a freeze window. Deploy now is refused in a protected environment. A held push belongs to the team that owns the stack's services: an admin of that team decides it, and when the services belong to different teams the decider needs the admin role in every one of them.
- A push answers 202 and joins the deploy queue as one attempt under the app name, so the global deploy cap applies. Deploys of one stack run one at a time, at most one push waits (the newest), and a commit already deployed or older than the deployed or waiting one is ignored. The apply is bounded by the `compose.repo_deploy_timeout` runtime setting. Manual compose deploys, rollbacks and redeploys of the stack wait for a running push. The git poller does not poll compose sources.
- A queued compose push shares the deploy queue and its global cap with every other app, so it can wait behind other deploys. Approving a held compose push, or the end of a freeze window, applies the stack before that step returns. A freeze window on the stack, on any of its services or a global one holds a waiting push, and a released or approved compose push is not applied while one is active unless the request overrode the freeze (it fails with the freeze reason; push again after the window). When the freeze state cannot be read, the deploy waits. Deploy now records the commit's parent and time, so a later push of an older commit is ignored.
- A push deploy runs without a caller, so a file that bind-mounts a host directory is refused there; deploy that stack by hand as a root user. A push that adds a service whose name another app already uses fails with 409.
- The path is at most 512 bytes, with no control or format characters.
- An app has either a compose source or a single-service git source, never both (409).
- Removing the stack (`DELETE /api/v1/apps/{name}/compose`) cancels its queued, held and approval-waiting deploys. The repository stays connected, but pushes do nothing until the stack is deployed again by hand.
- Commit times more than a day ahead of the server clock are not used to order pushes.

### Build services from the repository

A service with `build:` is built from the pushed commit, then the stack is deployed with the built images. A failed build fails the deploy and the running stack is left alone. Build output is in the deploy's log.

```yaml
services:
  web:
    build:
      context: ./web
      dockerfile: Dockerfile.prod
      target: runtime
      args:
        VERSION: ${VERSION:-dev}
  db:
    image: postgres:17
```

- `context`, `dockerfile`, `target` and `args` are read. Paths are relative to the compose file and must stay inside the repository, symlinks included. A URL context is refused.
- `${VAR}` reads the plain env vars of the stack. A variable with no value and no default fails the deploy. Generated `SERVICE_*` values are refused, because build args stay in the image. Do not put secrets in `args`.
- `cache_from`, `cache_to`, `labels`, `tags`, `platforms` and similar tuning keys are ignored with a note in the log. Every other key, such as `privileged`, `network`, `ssh`, `secrets` or `additional_contexts`, is refused.
- Services behind `profiles:` are built and started only when you turn their profile on, see [Choose profiles for git deploys](#choose-profiles-for-git-deploys).
- One file may build up to `compose.repo_max_builds` services (default 20). Two services or apps never share an image repository: a build whose image name belongs to another app is refused.
- Builds follow the same secret scan, builder policy, build record and scan gates as any other app build. They count towards `compose.repo_deploy_timeout`, so raise it for slow builds.
- A rollback runs the image built for that revision and does not build again. The image must still be on the server, so keep enough images in the image retention setting.
- Compose previews of pull requests still refuse `build:`.

### Use files from the repository

```yaml
services:
  web:
    image: nginx:1.27
    env_file: web.env
    volumes:
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
    configs:
      - source: mime
        target: /etc/nginx/mime.types
configs:
  mime:
    file: ./mime.types
```

- A relative mount of a single file and a `configs:` entry with `file:` are copied into the container at deploy time. Nothing on the host is mounted, and changes the app makes to the file are not kept. A push that changes the file recreates the service.
- Files must be non-empty UTF-8 text inside the repository. The limits are the ones for service files: `APP_SERVICE_FILE_MAX_BYTES` for one file and `APP_SERVICE_FILES_MAX_TOTAL_BYTES` for all repository files of the stack. Directories are refused: list each file, or build them into an image.
- `env_file:` is merged under `environment:`, which wins, and its values are used as written. A file that is not in the repository is skipped with a note in the log, so set those variables on the app.
- File contents and `env_file` values go through the secret scan under the policy of the service that uses them, before anything is built.
- File contents and `env_file` values are saved in the compose revision, where anyone who can read the app can see them. Keep secrets in app env vars or secret placeholders. Top-level `secrets:` with `file:` stay refused.
