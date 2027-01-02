---
title: "app.yaml reference"
description: Complete reference for app.yaml - the declarative app spec for Levelrail
"og:image": "https://docs.levelrail.com/public/og/app-spec-reference.png"
"twitter:image": "https://docs.levelrail.com/public/og/app-spec-reference.png"
"og:url": "https://docs.levelrail.com/app-spec-reference"
---

`app.yaml` is the declarative spec Levelrail reads from your repo: services, their build and runtime settings, and the managed databases they use. Every field below is validated against the embedded JSON Schema (`internal/spec/schema/app.schema.json`). An unknown key is an error.

Levelrail looks for the file under these names, in this order: `app.yaml`, `app.yml`, `deploy.yaml`, `deploy.yml`, then the product's own name with a `.yaml` or `.yml` extension. Generic names come first so a repo with a committed `app.yaml` keeps working.

To start a new file, run `levelrail-cli apps init`. It writes a valid `app.yaml` with each optional field as a commented line, showing its type and default. Pick a starter with `--type web|worker|static` (a worker has no public domain, a static site has no port). Stack starters come from `levelrail-cli stack init`.

## Minimal example

The smallest valid file deploys one prebuilt image. A flat file with only `name`, `image` and `port` at the top level fails validation: the schema needs `version` and a `services` map.

```yaml
version: 1
services:
  web:
    image: nginx:1.27
    port: 80
```

Check any file before you deploy it with `levelrail-cli apps validate --file app.yaml`.

## Full example

```yaml
version: 1
services:
  web:
    build:
      type: dockerfile        # dockerfile | compose | railpack | static | image
      path: ./Dockerfile
      baseDirectory: apps/web # build context subdirectory, for monorepos
    domains:
      - app.example.com
    port: 3000
    host_port: 30001        # pin the host-side port; omit to let Docker assign one
    bind_address: private   # private (default, loopback only) | public | a literal IP
    health:
      readiness: { path: /healthz, interval: 5s, timeout: 2s }
      liveness:  { path: /healthz, interval: 30s, failures: 3 }
      readyTimeout: 90s     # how long a fresh deploy waits for readiness before failing; default 60s
    resources:
      memory: 512Mi
      cpu: 0.5
    env:
      DATABASE_URL: { from: postgres.main.url }
      API_KEY:      { secret: true, required: true }
      STRIPE_KEY:   { vault: { path: myapp/config, key: stripe_key } }
      LOG_LEVEL: debug        # plain string shorthand for a literal value
    replicas: 2
    strategy: rolling         # rolling | recreate | blue-green
    labels:
      team: platform
      tier: frontend
    volumes:
      - name: data              # named Docker volume
        path: /var/lib/data
      - hostPath: /srv/web/uploads  # bind mount, honoured by "deploy", not by "apps create --file"
        path: /uploads
        readOnly: true
    hooks:
      preDeploy: rails db:migrate
      postDeploy: curl -f https://hooks.example.com/deployed
    command: ["node", "server.js", "--port", "3000"]  # overrides the image's own CMD
    egress:
      mode: allowlist       # outbound traffic limited to the hosts below
      allow:
        - { host: api.stripe.com, port: 443 }
    dependsOn: [worker]     # start order across sibling services
    startAfter: ["database:main"] # wait for other apps or databases, also after a reboot
databases:
  main:
    engine: postgres          # postgres | redis | mysql | mongodb | mariadb | keydb | clickhouse | dragonfly | valkey
    version: "16"
    backup: { schedule: "0 3 * * *", retain: 7 }
    ephemeralInPreviews: true # opt in to a disposable per-pull-request instance, see below
```

A prebuilt image needs no build block: `image: ghcr.io/your-org/web:1.0` on the service is shorthand for `build: { type: image, image: ... }`.

## Field reference

### Top level (`Spec`)

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `version` | integer | yes | none | Must be exactly `1` (`schema: const: 1`). |
| `services` | map of name to `Service` | yes | none | At least one service required. Keys must match `^[a-z][a-z0-9-]*$` (lowercase alphanumeric and hyphens, starting with a letter). |
| `databases` | map of name to `Database` | no | none | Same key pattern as `services`. |

### `Service` (an entry under `services`)

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `build` | `Build` | one of `build`/`image` | none | How the service's image gets built. |
| `image` | string | one of `build`/`image` | none | Shorthand for `build: {type: image, image: ...}`: deploy a prebuilt image as-is. Works with `replicas`, `strategy` and every other service field. Setting both is an error unless `build.type` is `image` with the same reference. |
| `domains` | list of string | no | none | Public hostnames routed to this service. A domain can only be claimed by one service across the whole spec. |
| `port` | integer | conditional | none | 1 to 65535. Required unless `build.type` is `static`; must be omitted when `build.type` is `static`, since a static site has no running container to route to. |
| `host_port` | integer | no | auto-assigned | 1 to 65535. Pins the host-side port Docker binds `port` to. Omit to let Docker assign one. Must be omitted when `build.type` is `static`. |
| `bind_address` | string | no | `private` | `private` (loopback only), `public` (every interface, an explicit opt-in), or a literal IP (a specific host interface or a WireGuard mesh peer address). Picks which network interface `port` (and `host_port`, if pinned) publishes to; see [Bind addresses and exposure](#bind-addresses-and-exposure) below. Must be omitted when `build.type` is `static`. |
| `health` | `Health` | no | none | Readiness and liveness probe configuration. |
| `resources` | `Resources` | no | none | Memory and CPU limits. |
| `env` | map of name to `EnvVar` | no | none | Environment variables. See the `EnvVar` shapes below. |
| `replicas` | integer | no | `1` | Minimum 1 if set. |
| `strategy` | string | no | `blue-green` | One of `rolling`, `recreate`, `blue-green`, `canary`. `canary` saves the `canary` block as the app's default for staged canary releases; the stable app itself still rolls out blue-green. |
| `canary` | object | no | none | Staged canary policy, see `Canary` below. |
| `labels` | map of string to string | no | none | Arbitrary operator-supplied Docker labels applied to the container at create time. See Validation below for the limits enforced on these. |
| `volumes` | list of `Volume` | no | none | Named Docker volumes and host-directory bind mounts this service's container mounts. |
| `hooks` | `Hooks` | no | none | Pre/post-deploy commands run inside the container. Not meaningful when `build.type` is `static` or `compose`. |
| `jobs` | list of `Job` | no | none | Cron-scheduled commands, each run in a fresh container of this service's image or exec'd into it. See [Scheduled jobs](/scheduled-jobs). Not meaningful when `build.type` is `static` or `compose`. |
| `command` | list of string | no | none | Overrides the image's own default `CMD`. A plain argv list, never shell-interpreted. |
| `entrypoint` | list of string | no | none | Overrides the image's own `ENTRYPOINT`. A plain argv list, never shell-interpreted. Removing it keeps the stored value. |
| `user` | string | no | image's `USER` | Container user as a name or uid, optionally `:group` or `:gid` (no spaces or shell characters, max `APP_SERVICE_USER_MAX_LEN`, default 64). Applies inside the container only; `root` is allowed, as in Docker. |
| `working_dir` | string | no | image's `WORKDIR` | Absolute working directory (max `APP_SERVICE_WORKING_DIR_MAX_LEN`, default 1024). Changing either recreates the container. |
| `runtime` | object | no | none | Allowlisted docker options, see [Runtime options](runtime-options.md) |
| `egress` | `Egress` | no | open egress | Limits outbound traffic to an allowlist of host and port pairs. See [`Egress`](#egress). |
| `loadbalancer` | `LoadBalancer` | no | none | Balances traffic across the service's replicas. See [Load balancing](/load-balancing). |
| `budget` | `Budget` | no | none | Monthly egress and cost cap with alerts and an optional throttle or pause. See [`Budget`](#budget). |
| `next` | `Next` | no | none | Next.js options. See [`Next`](#next). |
| `autoscale` | `Autoscale` | no | none | Scales replicas on CPU, memory or request load between a minimum and maximum. Cannot be combined with `replicas`. See [`Autoscale`](#autoscale). |
| `dependsOn` | list of string | no | none | Sibling `services:` keys this service waits on: the reconciler does not create this service's container until every named dependency has at least one running container. Start order only, real Docker Compose's own default `depends_on:` semantic (`service_started`), not a wait for the dependency's own readiness or health check. Each entry must name a real sibling service with a single running container (not `static` or `compose`), and a cycle between services fails validation. |
| `startAfter` | list of string | no | none | `app:<name>` or `database:<name>` entries that must be running and ready before this service starts, including after a server reboot. Only a service that is not already running is held, and only for `apps.start_after_timeout` (default 5 minutes), after which it starts anyway. A cycle is rejected. Omit the field to keep what the dashboard or CLI saved, set `[]` to clear it. |
| `tolerations` | list of `Toleration` | no | none | Lets the service land on nodes carrying matching taints. Each entry has `key`, `operator` (`Equal` or `Exists`), `value` and `effect` (`NoSchedule`, `PreferNoSchedule`, `NoExecute`). Without a matching entry a tainted node is skipped. |
| `affinity` | `Affinity` | no | none | Steers placement by node labels and by the workloads on each node: `node_required` and `node_preferred` match node labels, `together` pulls the service next to named workloads, `apart` keeps it away from them. Omitted keeps plain resource-aware placement. |
| `workload` | string | no | `replicated` | `replicated`, `per-node` or `ordered`. `per-node` runs one replica on every eligible node (a DaemonSet style service). `ordered` is reserved: validation accepts it, but the reconciler does not read it yet, so it still runs as `replicated`. See [`Workload`](#workload). |
| `perNode` | `PerNode` | no | none | Only with `workload: per-node`. |
| `ordered` | `Ordered` | no | none | Reserved, not yet scheduled. Required with `workload: ordered`. |
| `sidecars` | list of `Sidecar` | no | none | Companion containers started before the app container and stopped after it. See [`Sidecar`](#sidecar). |
| `init` | list of `InitContainer` | no | none | Commands run to completion, in order, before the app container on every start. See [`InitContainer`](#initcontainer). |
| `restart` | string | no | none | `"no"` or `on-failure` (also `on-failure:N`, N a non-negative integer that is accepted and ignored) runs the service to completion, the same as a compose `restart:`: exit code 0 marks it `Completed` and it is not restarted; a nonzero exit is restarted with crash backoff. `always` and `unless-stopped` keep the default. Any other value fails validation. A redeploy from app.yaml replaces the stored value, so keep `restart` in the file. Not supported by `apply` yet. |

### `Build`

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `type` | string | yes | none | One of `dockerfile`, `compose`, `railpack`, `static`, `image`. |
| `path` | string | conditional | none | Required when `type` is `compose`. Optional for `dockerfile`, `railpack` and `static` (for example, a non-default Dockerfile path). Rejected for `image`. |
| (static deploys) | | | | A `static` deploy has no container, so it skips the readiness gate: it fetches the source, copies it to the embedded file server, records a content digest (which makes `rollback-to` work), logs the fetch and publish steps in the build log, and settles as soon as the site is published. |
| `baseDirectory` | string | no | repo root | Subdirectory used as the build context, for a monorepo (`apps/web`). Must be relative and stay inside the repo. Rejected for `image` and `compose` (a compose file's own `context:` already scopes each service). |
| `watchPaths` | list of globs | no | every push | A push deploys only when a changed file matches. Rejected for `image`. See [Monorepos](/monorepos). |
| `watchPathsIgnore` | list of globs | no | none | Changes to these files alone never deploy. |
| `image` | string | conditional | none | Full registry reference such as `ghcr.io/org/app:v1.2.3`. Required when `type` is `image`, rejected otherwise. Nothing is built; the image is deployed as is. |
| `registryCredential` | string | no | none | Name of a registry credential saved in Levelrail, used to pull `image` from a private registry. Empty means an unauthenticated pull. |
| `args` | map of string to string | no | none | Dockerfile build-time `ARG` values, passed through to BuildKit as `--build-arg` equivalents. Only meaningful when `type` is `dockerfile`. Values are plain text and end up in image history, so never put a secret in `args`. |
| `target` | string | no | last stage | Dockerfile stage to build. Wins over the app's saved build target setting. Only valid when `type` is `dockerfile`. |
| `secrets` | list of string | no | none | Names of app secrets mounted as BuildKit secrets with the same id, for `RUN --mount=type=secret,id=NAME`. Each name must be a valid variable name, unique, and already created under the app's secrets. A secret is usable only after it is enabled for build use (`apps secrets set --build-time`, or `apps secrets build-time`); otherwise the deploy fails. Preview (pull request) builds reject `secrets` unless `APP_PREVIEW_BUILD_SECRETS` is set to a true value on the control plane (default off). The value is never written to the image, but log masking only catches the exact value, not encoded forms, and anyone who can change the Dockerfile can read an enabled secret during the build. Only valid when `type` is `dockerfile`; the cap is `APP_BUILD_SECRETS_MAX` (default 20). |

### `Egress`

Opt-in outbound allowlist for one service. Without it the service's outbound traffic is unrestricted. Not valid with `build.type` of `static` or `compose`.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `mode` | string | yes | Only `allowlist` is supported. |
| `allow` | list of `{host, port}` | yes, at least one entry | `host` is a hostname or IPv4 address (re-resolved periodically, not pinned at deploy time). `port` is 1 to 65535. |

### `Volume` (an entry under `volumes`)

Exactly one of `name` or `hostPath` must be set:

- `name`: declares a named Docker volume (scoped to this service)
- `hostPath`: a bind mount of a real directory on the node where the service runs

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `name` | string | conditional | none | A named Docker volume, scoped to this service (two services can each declare a volume named `data` without colliding). Must match `^[a-z][a-z0-9-]*$`. |
| `hostPath` | string | conditional | none | An absolute path on the host to bind-mount. Rejected if relative or under a protected system path (see Validation below). |
| `path` | string | yes | none | The container-side mount path. |
| `readOnly` | boolean | no | `false` | Mounts read-only inside the container. Only meaningful with `hostPath`; rejected on a named volume. |
| `requireMount` | boolean | no | `false` | Refuses to start the app while `hostPath` is not on a mounted disk other than the root filesystem, so an unmounted external drive never gets an empty folder. Checked on every reconcile pass (Linux only, a no-op elsewhere); an unmount later raises a not-ready alert without stopping the app. A path with a symlink in it is not followed and fails the check. The container then gets restart policy `no` and Levelrail starts it once the check passes. |

`apps create --file` attaches named volumes only. A `hostPath` entry is refused before the app is created, with a message naming the alternative. For a host bind mount on a new app, use a compose file with `apps deploy-compose <name> --file`, for example `- /srv/cfg:/usr/share/nginx/html:ro` (the `:ro` suffix mounts it read-only).

**Constraint**: Two volumes on the same service can never share a `path`.

### `Health`

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `readiness` | `Probe` | no | none | Checked before cutting traffic to a new container. See [Health checks](#health-checks). |
| `liveness` | `Probe` | no | none | Checked on a running container to detect a crashloop. |
| `startup` | `Probe` | no | none | Holds `liveness` off until it passes once, so a slow starter is not restarted while it boots. It is checked every `interval` (default 5s) and a container that fails it `failures` times in a row (default 30) is restarted. With no `readiness` probe, a deploy also waits on this probe before cutover. |
| `selfHeal` | `bool` | no | `true` | Set `false` to stop Levelrail recreating or restarting the app on its own: a missing or stopped container, a container running a different image than the deploy, config drift and failed liveness probes are then left alone. The app shows `DriftRepairDisabled` and one timeline event notes the first skipped repair. |
| `readyTimeout` | string | no | `60s` | Duration string matching `^[0-9]+(ms\|s\|m\|h)$`. How long a fresh deploy waits for `readiness` to pass before the deploy is marked `ReadinessFailed`. Raise this for a service with a genuinely slow cold start (JVM warm-up, a large migration, a slow external connection) instead of it being falsely flagged as failed; the platform still self-heals on the next resync once the container is actually healthy, but this avoids the false signal in the meantime. |

### `Probe`

A probe is an HTTP(S) request (set `path`), a command run inside the container (set `exec`), or a TCP connect (set `tcp: true`). Set exactly one. HTTP and TCP probes use the service `port` unless the probe sets its own `port`.

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `path` | string | one of `path`/`exec` | none | HTTP path to request, starting with `/`. |
| `scheme` | string | no | `http` | `http` or `https`. |
| `host` | string | no | none | `Host` header to send, and the TLS server name for certificate verification. A bare hostname or `host:port`. |
| `headers` | map of strings | no | none | Extra request headers, for example `X-Forwarded-Proto: https`. Values are stored in plain text, so `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key` and `X-Auth-Token` are refused, as are `Host` (use `host`) and framing headers. Up to `APP_PROBE_MAX_HEADERS` (default 10) headers of `APP_PROBE_MAX_HEADER_BYTES` (default 1024) bytes each. A remote server needs an agent that supports headers. |
| `tls_skip_verify` | boolean | no | `false` | Accept any certificate. Only valid with `scheme: https`; meant for the self-signed certificates most images generate for themselves. Verification stays on unless this is set. |
| `follow_redirects` | boolean | no | follow | `false` judges a 3xx response itself against `expected_status` instead of following it. Left unset, redirects are followed (up to `APP_PROBE_MAX_REDIRECTS`, default 10), which is how probes behaved before this field existed. A redirect is followed only on the probed host and port, never from `https` to `http`. A health path that redirects anywhere else, including the app's public domain, fails the probe. |
| `expected_status` | string, integer, or list | no | `200-299` | Accepted status codes: a code (`204`), a range (`200-399`), a comma-separated string (`"200,301-302"`), or a list (`[200, "301-302"]`). |
| `exec` | string or list | one of `path`/`exec` | none | A string runs through `/bin/sh -c`; a list runs as argv (for images with no shell). Exit code 0 means healthy. Runs through the Docker Engine API, bounded by `timeout`; its output (capped at `APP_PROBE_EXEC_OUTPUT_BYTES`, default 512) shows up in the failure reason. A command that hangs past `timeout` is reported as failed, but Docker has no API to kill an exec'd process, so it keeps running inside the container. |
| `tcp` | boolean | one of `path`/`exec`/`tcp` | `false` | Healthy when a TCP connection to the probed port opens. Needs a service `port`, and cannot be combined with `path` or `exec`. |
| `port` | integer | no | service `port` | Container port an HTTP or TCP probe connects to, for example a metrics or admin listener. 1 to 65535, not valid with `exec`. The app must listen on `0.0.0.0`. The port is published on the host loopback (or the mesh address on a remote mesh server) only for the probe, and no public traffic is routed to it. It is published only when the service has a `port`. |
| `interval` | string | no | `2s` (`APP_PROBE_DEFAULT_INTERVAL`) | Duration string matching `^[0-9]+(ms\|s\|m\|h)$`, for example `5s`. |
| `timeout` | string | no | `2s` (`APP_PROBE_DEFAULT_TIMEOUT`) | Same duration pattern as `interval`. |
| `failures` | integer | no | none | Minimum 1 if set. |

### Health checks

Readiness gates cutover: the new container must pass it before the old one is retired. A `startup` probe holds liveness off until a slow start finishes. Liveness runs on every reconcile pass against a running container and restarts it after `failures` consecutive failures. Every automatic repair (restart, recreate, image drift fix) is recorded as a `self_heal` event on the app timeline with its reason: `container_missing`, `container_stopped`, `image_drift`, `config_drift` or `liveness_failed`. An HTTP probe needs a `port`; an exec probe does not, so a worker with nothing listening can still have one.

```yaml
health:
  readiness:
    path: /api/health
    scheme: https
    tls_skip_verify: true      # self-signed certificate inside the container
    headers:
      X-Forwarded-Proto: https
    follow_redirects: false
    expected_status: 200-399   # a login redirect counts as up
    port: 9090                 # health listener separate from the app port
  liveness:
    exec: pg_isready -U app    # or [pg_isready, -U, app]
    timeout: 5s
    failures: 3
```

Every probe result lands in the app's `Ready` condition (reason `ReadinessFailed`, `RunningNotReady`, `LivenessDegraded`, and so on), and the message says exactly what failed, for example:

- `GET https://127.0.0.1:32768/health returned 302 to /login; set follow_redirects or expected_status (currently 200-299)`
- `GET https://127.0.0.1:32768/ : TLS verification failed: x509: certificate signed by unknown authority; set tls_skip_verify for a self-signed certificate`
- `exec "redis-cli -p 6390 ping" exited 1: Could not connect to Redis at 127.0.0.1:6390: Connection refused`
- `GET http://127.0.0.1:32768/healthz timed out after 2s`

The same settings are editable in the dashboard (app, then Health), with `levelrail-cli apps health set`, and through `PUT /api/v1/apps/{name}/health`.

A Compose file's `healthcheck:` is translated into a readiness probe: a `curl`/`wget` command becomes an HTTP(S) probe that keeps the tool's own semantics (`curl -L` follows redirects, `curl -f` accepts any status below 400, `-k`/`--no-check-certificate` skip TLS verification), `start_period` widens the readiness budget, and any other command (`pg_isready`, `redis-cli ping`, `mysqladmin ping`) becomes an exec probe. A bare `/dev/tcp` connect check is not translated.

### `Resources`

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `memory` | string | no | none | Pattern `^[0-9]+(Mi\|Gi)$`, for example `512Mi`. |
| `cpu` | number | no | none | Must be greater than 0 if set. |
| `requests` | object | no | the limits | `memory` (same pattern as `memory`) and `cpu` (cores). The capacity placement and team or project quotas reserve for each replica. A field left out reserves its limit, so an app without `requests` is counted exactly as before. Each request may not exceed its limit. The limits stay the container's cgroup cap. |
| `swapMemory` | string | no | none | Same pattern as `memory`. Docker's `MemorySwap`: the combined memory+swap ceiling, not swap on top of memory, so it must be at least `memory` and requires `memory` to also be set. |
| `cpuSet` | string | no | none | Docker's `cpuset-cpus` format, for example `0-3` or `0,2`. Pins the container to specific host CPUs. |
| `gpu` | `all`, integer, or object | no | none | Requests NVIDIA GPUs. `all`, a count such as `2`, or `{count: 2}` / `{devices: ["0", "GPU-uuid"]}` (device indexes or UUIDs win over count). The app is refused on a node without a GPU and the nvidia container runtime, and moving it to such a node is rejected. See [AI models](/ai-models#gpu-nodes). |

### `Security`

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `read_only_rootfs` | boolean | no | inherit | `true` mounts the container root filesystem read-only. Levelrail adds a tmpfs on `/tmp` and `/run` (size from `APP_CONTAINER_READONLY_TMPFS_MB`, default 64, mounted `nosuid,nodev`, not `noexec`) unless a volume or bind mount already uses that path. Declared volumes and bind mounts stay writable. Omit it to follow `APP_CONTAINER_READONLY_ROOTFS` (off by default); `false` opts this app out of a fleet-wide `true`. Changing it recreates the container once. Not allowed together with `files` (they are copied into the root before start) or on a static build. |

An app that writes elsewhere (an nginx cache under `/var/cache/nginx`, a database data directory, an upload folder) needs a volume at that path, or it fails with `Read-only file system` in its logs. Fleet-wide `true` skips services that declare `files`.

### `LoadBalancer`

All fields are optional. Durations are Go duration strings such as `500ms`, `5s` or `2m`. See [Load balancing](/load-balancing) for behavior.

| Field | Type | Description |
| --- | --- | --- |
| `algorithm` | string | `round_robin` (default), `least_conn`, `ip_hash`, `client_ip_hash`, `uri_hash`, `cookie` or `weighted`. |
| `cookie_name` | string | Sticky cookie name. Only with `algorithm: cookie`, default `lb`. |
| `weights` | list of integer | 1 to 100 per replica, indexed by replica number. Only with `algorithm: weighted`. |
| `active_health` | object | `path` (required, starts with `/`), `interval`, `timeout` (shorter than `interval`), `passes`, `fails`, `expect_status`. |
| `passive_health` | object | `max_fails`, `fail_duration`. |
| `retries` | object | `count` (0 to 10), `try_duration`, `try_interval`. |
| `slow_start` | duration | Weight ramp for a new replica. Weighted only. |
| `drain_timeout` | duration | How long open streams survive a cutover. |
| `request_timeout` | duration | Upstream response header timeout. |
| `rate_limit` | object | `rps` (required), `burst`. Per client address. |
| `upstream_tls` | object | `server_name`, `insecure_skip_verify`. Speak HTTPS to replicas. |

### `Budget`

All fields are optional, but at least one of `egress` and `cost` is required. See [Spend caps](/spend-caps) for behavior.

| Field | Type | Description |
| --- | --- | --- |
| `egress` | string | Monthly egress limit such as `500GiB` (binary) or `2TB` (decimal). |
| `cost` | number | Monthly cost ceiling in the configured currency. |
| `action` | string | What happens at 100 percent: `none` (default, alert only), `throttle` or `pause`. |
| `thresholds` | list of integer | Alert levels in percent, 1 to 100, at most eight. Default `[50, 80, 100]`. |
| `throttle_rps` | integer | Requests per second per client while throttled. Default 5. |

### `Workload`

`workload: per-node` runs one replica on every node that can take it. A node is skipped when it is cordoned, offline, tainted without a matching toleration, outside the node selector, or fails `affinity.node_required`. A node that joins gets a replica on the next reconcile pass, and a node that stops being eligible loses it. `replicas` is the node count and is shown per node in the app's `replica_nodes`. Volumes are per node, each node gets its own.

`ordered` is reserved: these fields validate, but nothing reads them yet, so the service deploys as `replicated`.

`perNode` fields (with `workload: per-node`) (with `workload: per-node`):

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `onDrain` | string | `keep` | `keep` leaves a replica on a node that is cordoned or carries a `NoSchedule` taint, and only a node that is offline or has a `NoExecute` taint loses it. `evict` removes the replica from any node that stops being eligible. |

`ordered` fields (with `workload: ordered`):

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `replicas` | integer | none | Number of ordinals, at least 1. Required. |
| `start` | string | `sequential` | `sequential` or `parallel`. |
| `partition` | integer | `0` | Ordinals below this keep the old release on update. At most `replicas`. |

Refused for both kinds: `domains`, a `rollout.max_surge` above 0, `static` and `compose` builds, and a service name longer than 55 characters. A `per-node` service also refuses `replicas` and `strategy`.

### `InitContainer`

Runs before the app container is created or restarted, on every replica start. Entries run one at a time in list order, and the first failure stops the chain: the deploy fails, the app container is not started, and the message carries the tail of the init container's output with secret values masked. At most 8 entries, and not with `static` or `compose` builds.

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `name` | string | yes | none | Lowercase name, unique within the service. |
| `image` | string | no | the service image | Image to run. Empty runs the service's own image, the usual choice for a migration. |
| `command` | list of string | yes | none | Argv, never shell-interpreted. |
| `env` | map of string to string | no | none | Literal variables added to the service's own environment for this step. |
| `timeout` | duration | no | `deploys.init_timeout_seconds` | Longest run before the step fails, such as `2m`. |

### `Sidecar`

A companion container such as a log shipper or proxy. It starts before the app container, mounts the same volumes and environment, joins the app's network, and is removed after the app container is stopped. When the app container restarts, its sidecars are replaced, and one that exits while the app runs is started again on the next pass. At most 8 entries, and not with `static` or `compose` builds. A sidecar that fails to start fails the deploy with the `SidecarFailed` reason.

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `name` | string | yes | none | Lowercase name, unique within the service. |
| `image` | string | yes | none | Image to run. |
| `command` | list of string | no | the image command | Argv, never shell-interpreted. |
| `env` | map of string to string | no | none | Literal variables added to the service's own environment. |

### `Next`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `cache` | string | `none` | `none` or `redis`. `redis` shares the ISR and data cache across replicas. |

With `cache: redis` the deploy needs a linked Redis database (`levelrail-cli databases create --name X --engine redis`, then `databases link`). Levelrail then sets `LEVELRAIL_NEXT_CACHE_URL` from that link and `NEXT_BUILD_ID` to the deploy id at build and runtime, never overriding values you set. The cache handler package is `kit/next-cache-handler`.

### `Autoscale`

`max`, `metric` and `target` are required. `autoscale` owns the replica count, so `replicas` must be left out. See [Autoscaling](/autoscaling) for behavior.

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `min` | integer | `1` | Fewest replicas. |
| `max` | integer | none | Most replicas, at most the operator's `APP_AUTOSCALE_MAX_REPLICAS` (default 20). |
| `metric` | string | none | `cpu_percent`, `memory_percent` or `requests_per_replica`. |
| `target` | number | none | Value to hold the metric at. Percent of the limit for CPU and memory, requests per second for `requests_per_replica`. |
| `scale_up_tolerance` | integer | `10` | Scale up only when the metric is this many percent above `target`. |
| `scale_down_tolerance` | integer | `30` | Scale down only when the metric is this many percent below `target`. |
| `scale_up_cooldown` | duration | `1m` | Minimum wait between scale ups. |
| `scale_down_cooldown` | duration | `10m` | Minimum wait after any change before scaling down. |
| `stabilization` | duration | `5m` | A lower count must be recommended this long before it is applied. |
| `max_step_up` | integer | `4` | Most replicas added in one step. |
| `max_step_down` | integer | `1` | Most replicas removed in one step. |

### `Canary`

Defaults for a staged canary release (`levelrail-cli apps canary start --stages ...`). Set `strategy: canary` or this block and a deploy saves it for the app. Unset fields use the operator's `APP_CANARY_*` defaults. See [Canary deploys](/canary-deploys).

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `stages` | list of integers | `[10, 25, 50, 100]` | Ascending traffic percents. A stage of 100 means promote. |
| `interval` | duration | `5m` | How long each stage observes traffic before it may advance. |
| `max_error_rate` | number | `0.02` | Roll back when the canary's 5xx rate exceeds the stable release's by more than this fraction (0.02 is two points). |
| `max_p95_ratio` | number | `1.5` | Roll back when the canary's p95 latency exceeds this multiple of the stable release's. |

### `processes` (web, worker, release)

<img src="/assets/screenshots/app-processes-light.png" alt="Levelrail Services tab with the Workers and release card showing process counts and the release command" className="block dark:hidden" />
<img src="/assets/screenshots/app-processes.png" alt="Levelrail Services tab with the Workers and release card showing process counts and the release command" className="hidden dark:block" />

One build, several processes. Every process runs the service's image with the same env, secrets and volumes, and they deploy and roll back together.

```yaml
services:
  shop:
    build: { type: dockerfile }
    port: 3000
    processes:
      web: { replicas: 2 }
      worker: { command: [bundle, exec, sidekiq], replicas: 2, resources: { memory: 512Mi } }
      release: { command: [bin/rails, "db:migrate"], timeout: 10m }
```

| Name | Fields | Behaviour |
| --- | --- | --- |
| `web` | `command`, `replicas`, `resources` | Optional. Another way to write the service's own settings. Only web gets ports and domains. |
| `release` | `command` (required), `timeout` | Runs once per new image in a fresh container before cutover. If it fails, the old release keeps serving and workers are not changed. |
| any other name | `command` (required), `replicas` (default 1, `0` stops it), `resources` (`memory`, `cpu`) | A worker. It moves to a new image after web is ready, and is restarted if it exits. |

- A failed release is not retried for the same image. Retry it with `levelrail-cli apps processes <app> --retry-release`, or deploy a fix.
- See and scale processes with `levelrail-cli apps processes <app> --scale worker=4`, or `GET /api/v1/apps/{name}/processes` and `PUT /api/v1/apps/{name}/processes/{process}`. Counts read as running/wanted (`2/3`); only the wanted count shows when the app's server cannot be reached.
- `levelrail-cli apps logs <app>` includes worker output and names the process on each line. A worker that keeps restarting fires the app's crash loop alert, but never an automatic rollback.
- A release cut off by a control plane restart counts as failed, so a half applied migration is never rerun on its own.
- Rolling back to an image that was already released does not run the command again.
- Omitting `processes` keeps what is stored. `processes: {}` removes it.
- Previews run the release command but start no workers. Single-service apps can opt in, see [workers in previews](/preview-environments#workers-in-previews).
- Sleep when idle stops web only. Suspending the app stops workers too.
- Not supported with `egress`, `restart`, or the `static` and `compose` build types.

### `Hooks`

Shell commands the reconciler runs inside the service's own container via the Docker Engine API's exec facility (`sh -c <command>`), not by shelling out.

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `preDeploy` | string | no | none | Runs once per deploy, before the readiness probe and before any old container is removed. A nonzero exit blocks the deploy: the new container is rolled back and whatever was previously running keeps serving. |
| `postDeploy` | string | no | none | Runs once per deploy, after the replica set has cut over and stale containers are removed. A nonzero exit is reported (`PostDeployHookFailed` reconcile condition) but never rolls back an already-successful cutover. |

**Rules**

- At least one of `preDeploy`/`postDeploy` must be set; an empty `hooks: {}` block is rejected.
- With more than one replica, each hook runs once per deploy, against the first replica, not once per replica.
- The latest outcome of each hook (exit code, output) is queryable via `GET /api/v1/apps/{name}/hook-runs`.
- A hook past the `deploy.hook_timeout` runtime setting (default 5m, 10s to 6h) counts as a nonzero exit.

### `Job` (an entry under `jobs`)

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `name` | string | yes | none | Unique within the service: lowercase letters, digits, `-` and `_`. |
| `schedule` | string | yes | none | 5-field cron expression. |
| `command` | list of string | yes | none | Argv list, never shell-interpreted. |
| `timezone` | string | no | `UTC` | IANA zone the schedule is read in. |
| `mode` | string | no | `fresh` | `fresh` (new container from the service's spec) or `exec` (inside the running container). |
| `concurrency` | string | no | `forbid` | `allow`, `forbid` or `replace`. |
| `timeout` | duration | no | 10m | Go duration such as `30s`, `10m`. |
| `retries` | integer | no | `0` | Retries after a failed attempt. |
| `retryBackoff` | duration | no | 10s | First retry delay, doubled each retry. |
| `catchUp` | string | no | `skip` | `skip` or `run-once`. |
| `catchUpLookback` | duration | no | 1h | How far back `run-once` still applies. |
| `cpu` | number | no | the service's | CPU cores for a fresh container. |
| `memory` | string | no | the service's | `256Mi` or `1Gi` form, fresh container only. |
| `warnAfter` | duration | no | none | Raises the running-too-long alert. |
| `enabled` | boolean | no | `true` | Keep the job but do not run it. |

See [Scheduled jobs](/scheduled-jobs) for how runs, retries and catch-up behave.

### `EnvVar` (an entry under `env`)

Each value under `env` is either a plain string scalar (a literal value) or
an object with these fields. 

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `from` | string | no | none | References another resource's computed value, for example `postgres.main.url`. |
| `secret` | boolean | no | `false` | The operator provides this value at deploy time through envelope-encrypted secret storage; it is never written to `app.yaml` or the git repo. |
| `required` | boolean | no | `false` | Only meaningful alongside `secret: true`: fail the deploy if no value has been provided, rather than starting the container with the variable unset. |
| `vault` | `VaultRef` | no | none | Resolves this value live from an external HashiCorp Vault instance instead of Levelrail's own envelope-encrypted storage. Mutually exclusive with `from` and `secret`. See [external secrets: HashiCorp Vault](/deploying-apps-configure#external-secrets-from-hashicorp-vault). |
| `secret` (object) | `{ conn, path, key, version? }` | no | none | Reads the value from a named secret connection at container create. The string form `secret://conn/path#key` is the same. Mutually exclusive with `from` and `vault`. See [named connection references](/vault-secret-references#named-connection-references). |

The object form must set at least one of `from`, `secret`, or `vault`.
`vault` is mutually exclusive with both `from` and `secret`: a given env
var resolves its value from exactly one source.

### `VaultRef` (external secrets integration)

<Accordion title="VaultRef field reference">
| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `path` | string | yes | none | The secret's path in Vault's KV v2 engine, for example `myapp/config`. Resolved against the mount path configured under Settings > Vault (default `secret`). |
| `key` | string | yes | none | The field name inside that secret's data, for example `api_key`. |

```yaml
env:
  API_KEY: { vault: { path: myapp/config, key: api_key } }
```

The value is read fresh from Vault immediately before the container is created and is never persisted by Levelrail.

If Vault is unreachable, not configured, or the secret/field doesn't exist, the deploy fails loudly rather than starting the container with the variable empty.
</Accordion>

### `Database` (an entry under `databases`)

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `engine` | string | yes | none | One of `postgres`, `redis`, `mysql`, `mongodb`, `mariadb`, `keydb`, `clickhouse`, `dragonfly`, `valkey`. |
| `version` | string | no | none | For example `"16"`. |
| `backup` | `Backup` | no | none | Backup schedule. |
| `ephemeralInPreviews` | boolean | no | `false` | Provision a full, disposable database of its own for every pull-request preview, destroyed with the preview and with no restore path. Only meaningful once the app's git source has preview environments enabled; see [Git integrations](/git-integrations) and [Preview environments](/preview-environments). |
| `isolatedInPreviews` | boolean | no | `false` | Give each preview its own credential on the existing database (a Postgres role or a Redis ACL user scoped to its own key prefix) instead of a new instance. Postgres and Redis only. Ignored when `ephemeralInPreviews` is also set. |
| `seedFrom` | string | no | `none` | With `ephemeralInPreviews`, `latest` restores the newest succeeded backup of the database with the same key as the preview's starting data, with fresh credentials (the source's secrets are never copied). `none` starts empty. With no backup, no restore runner, a different engine or too little free disk, the preview database starts empty and the preview status says why. |

### `Backup`

| Field | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `schedule` | string | yes | none | A cron expression, for example `"0 3 * * *"`. |
| `retain` | integer | no | none | Minimum 1 if set. |

### Procfile and app.json at deploy

A repo with a `Procfile` and no app spec (`app.yaml`, `app.yml`, `deploy.yaml`, `deploy.yml`) is translated at deploy time. A repo that has an app spec is never touched. This applies to a git-connected app that has not deployed yet and has no additional services or databases on its git source; an app already deployed keeps its single service. The offline `import config` command uses the same rules, so you can preview the result first.

```text
web: bundle exec puma
worker: bundle exec sidekiq
release: bundle exec rake db:migrate
```

- One service per process type. `web` gets the port (default 8080, set by the `deploy.procfile_default_port` runtime setting) and `PORT` set to match. Other types are workers; the required port is set on them but nothing needs to listen.
- `release:` becomes `hooks.preDeploy` on `web`, or on the first process when there is no `web` line.
- With a `Dockerfile` in the repo, services build from it and each Procfile command replaces the image `CMD` for that service. Without one, Railpack builds the app.
- `app.json` keys: `healthchecks` map to `health` (`startup` and `readiness` to readiness, `liveness` to liveness), `cron` entries to `jobs`, `scripts.dokku.predeploy` and `postdeploy` (and `scripts.postdeploy`) to hooks, `formation.<type>.quantity` to `replicas`, `env` values to service env.
- A `CHECKS` file, when it is among the translated files and `app.json` has no `healthchecks` for `web`, maps its first path line to `health.readiness`, with `TIMEOUT` as `timeout` and `ATTEMPTS` as `failures`. Text matches, host-prefixed lines, `WAIT` and extra paths produce findings. `app.json` healthchecks win when both exist.
- Add-on databases are not created at deploy. Each one yields a finding to create and link it.
- Anything else, such as `environments`, other scripts or healthcheck command checks, produces a finding. Findings appear as log lines in the deploy output and as warnings on the deploy result; nothing is dropped silently.

### Inline Dockerfile (no git repository)

Build from Dockerfile text you paste or upload, plus optional context files, with no git host. It is the no-git counterpart of `build.type: dockerfile` with `build.path`.

- Dashboard: the app's Source tab, Inline Dockerfile card.
- CLI: `apps deploy <app> --dockerfile-file ./Dockerfile` or `cat Dockerfile | apps deploy <app> --dockerfile -`, plus `--context-file conf/app.conf` (repeatable). Context files must be relative paths inside the current directory; symlinks and special files are refused.
- API: `POST /api/v1/apps/{name}/builds` with `{"build":{"type":"dockerfile"},"inline_source":{"dockerfile":"...","files":[{"path":"conf/app.conf","content":"..."}]}}`. It cannot be combined with `repo_url`, `upload_hash` or `from_cache`, and `build.path` and `build.base_directory` do not apply.

Limits are runtime settings: `deploy.inline_source_max_bytes` (default 256 KiB, the Dockerfile plus every file name and body) and `deploy.inline_source_max_files` (default 20). Content over either limit gets HTTP 413. File names must be clean relative paths: no `..`, no leading `/`, no backslash, and not `Dockerfile` itself.

The text is stored by its sha256 so a queued or retried deploy rebuilds the same bytes. Each app keeps its newest `deploy.inline_source_keep` sources (default 10); an hourly sweep deletes older ones unless a queued, held or running deploy needs them. Names that differ only by case or Unicode normalization, or a file that is also a parent directory of another, are refused. The deploy history shows the first 12 hex characters of the hash as its commit. The build context lives in a private temp directory (0700 directories, 0600 files) and is removed after the build. Builds use the same sandbox, base image, registry policy, deploy permission, freeze windows and protected environments as a git deploy. The audit log records the hash, byte size and file count, never the text.

## Bind addresses and exposure

Every published port (a service's `port`/`host_port`, and a managed database's public-access port; see [managing databases](/managing-databases)) binds to `bind_address`, resolved by `internal/bindaddr.Resolve`:

| Value | Resolves to | Meaning |
| --- | --- | --- |
| `private` (default, or omitted) | `127.0.0.1` | Reachable only from this host. On a remote node with a healthy WireGuard mesh, the main port binds to that node's mesh IP instead (never public), so the control plane's ingress can reach it; see [multi-node](/node-mesh#routing-to-apps-on-remote-nodes). |
| `public` | `0.0.0.0` | Reachable from any network that can route to this host. Requires the literal string `public`; blank or malformed values never resolve here. |
| any other value | itself | Treated as a literal IP (a specific host interface or, once the WireGuard mesh lands, a mesh peer address). Must parse as a valid IP. |

### Default behavior

`private` is the default for anything created after this field shipped. A service or database already exposed before the field existed was backfilled to `public` and keeps that exposure. The default applies to a new resource only when a redeploy or public-access change leaves `bind_address` unset.

## Validation

<Accordion title="Validation rules and implementation">
`spec.Parse` (`internal/spec/spec.go`) runs two layers. Both must pass before a caller sees a `Spec`.

### Layer 1: Structural shape

Checked against the embedded JSON Schema at `internal/spec/schema/app.schema.json` (compiled and cached by `compiledAppSchema` in `internal/spec/schema.go`).

Coverage:

- Required fields
- Enums
- String patterns (durations, memory sizes)
- Numeric ranges
- Rejection of unknown keys

YAML is decoded generically and round-tripped through JSON so the schema validator sees the same shapes as real JSON input.

### Layer 2: Semantic rules

Checked by `(*Spec).Validate` in `internal/spec/validate.go` for anything the schema can't express because it depends on multiple fields.

**Names**

- Service and database names must match `^[a-z][a-z0-9-]*$`.
- A domain can only be claimed by one service in the whole spec.

**Build configuration**

- `build.path` is required when `build.type` is `compose`.
- `build.image` is required when `build.type` is `image` and rejected for any other type. `build.path` and `build.baseDirectory` are rejected for `image`, and `build.baseDirectory` is rejected for `compose`.
- `build.baseDirectory` must be relative and must not escape the repository root.
- `routes`, `headers` and `static` are only meaningful when `build.type` is `static`; see [Static site routing rules](/static-routing).
- `build.args` is only meaningful when `build.type` is `dockerfile`. Set with any other build type, it is rejected rather than silently ignored. `build.secrets` follows the same rule. A secret is only usable from `build.secrets` after it is enabled for builds, which is off by default: use the Build switch on the secret's row on the app Environment page (it asks for confirmation when turned on), or `apps secrets build-time`.

Example of a build secret:

```yaml
services:
  web:
    build:
      type: dockerfile
      secrets: [NPM_TOKEN]
```

```dockerfile
RUN --mount=type=secret,id=NPM_TOKEN \
    NPM_TOKEN=$(cat /run/secrets/NPM_TOKEN) npm ci
```

**Port configuration**

- `port` is required unless `build.type` is `static`.
- `port` is forbidden when `build.type` is `static`.

**Strategy**

- `strategy`, if set, must be one of the three known values (a redundant check behind the schema's enum; `Validate` is documented as safe to call on a hand-built `Spec` that never went through schema validation).

**Service labels**

Checked by `ValidateLabels` (`internal/spec/labels.go`):

- At most 32 labels per service
- Keys up to 255 characters
- Values up to 4096 characters
- No empty keys
- No key starting with the reserved prefix `platform-reserved.` (kept open for the platform's own bookkeeping labels)

**Resource limits**

- `resources.requests.memory` and `resources.requests.cpu` may not exceed `resources.memory` and `resources.cpu` when both are set.
- `resources.swapMemory` requires `resources.memory` to also be set.
- `resources.swapMemory` must be at least `resources.memory` (checked during deploy translation in `internal/deploy`, since both values need byte conversion). Docker's `MemorySwap` is the combined memory+swap ceiling, not swap on top of memory.

**Egress**

- `egress` is rejected when `build.type` is `static` or `compose`. `mode` must be `allowlist` with at least one `allow` entry, each a hostname or IPv4 address with a valid port.

**Dependencies**

- Each `dependsOn` entry must name another service in the file, not itself, and not a `static` or `compose` service. A cycle is rejected.

**Hooks**

- `jobs` is rejected when `build.type` is `static` or `compose`, for the same reason as `hooks`. Job names must be unique within the service, the schedule must parse as a cron expression, `timezone` must be a known IANA zone, and durations must be positive.
- `hooks` is rejected when `build.type` is `static` (no container to run a command in) or `compose` (a wrapper that expands into N real services; one `hooks` block cannot unambiguously target any of them).
- An empty `hooks: {}` block is rejected at the schema layer (the schema's own `minProperties: 1`).

**Volumes**

- Each volume's `name` (if a named volume) must match `^[a-z][a-z0-9-]*$`.
- No two volumes on the same service may share a name or the same `path`.
- Each volume's `hostPath` (if a bind mount) must be an absolute path.
- `hostPath` is rejected under protected system paths: `/`, `/etc`, `/root`, `/boot`, `/sys`, `/proc`, `/var/lib/docker`, `/var/run/docker.sock`, or `/var/run`. `/var/run/docker.sock` is excluded by design (it's a full container-escape-to-host-root vector; this feature doesn't grant that capability).
- `hostPath` is also rejected when it is or sits inside a credential directory (`.ssh`, `.gnupg`, `.aws`, `.kube`, `.docker`), is a bare home directory such as `/home/deploy`, or is under `/var/log` or `/usr/local/etc`. Set `APP_BIND_ALLOWED_ROOTS` (colon-separated absolute directories, for example `/srv/apps:/mnt/nas`) on the control plane to allow bind mounts only inside those directories.
- `readOnly: true` on a volume with `name` set (not `hostPath`) is rejected (no meaning for a named Docker volume).

### Additional guard: strict YAML parsing

`spec.Parse` also runs `yamlUnmarshalStrict` (`KnownFields(true)`), a guard that catches struct tags and JSON Schema drifting apart. An unknown key is a decode error, not a silently dropped field.
</Accordion>

## Deploy trigger patterns

Trigger patterns are git source settings, not `app.yaml` fields. They decide which pushed refs deploy before any clone, so they sit with the branch and trigger mode. Set them on the app's Source tab, with `levelrail-cli apps git-source settings <app> --tag-pattern ... --branch-pattern ...`, or with `PUT /api/v1/apps/{name}/git-source/deploy-settings` (`tag_pattern`, `branch_pattern`).

| Setting | Mode | Empty value |
| --- | --- | --- |
| `tag_pattern` | `release` | Every tag push and every published GitHub release deploys, as before. |
| `branch_pattern` | `push` | Only pushes to the configured branch deploy, as before. |

- A list is comma or newline separated. Patterns match the short ref name: `refs/heads/` and `refs/tags/` are stripped, and a pattern that starts with `refs/` is rejected.
- `*` matches within one path segment (not `/`), `**` matches across `/`, `?` matches one character. Allowed characters are letters, digits and `- _ . / + @`. There are no regular expressions, classes or braces, and matching runs in time bounded by the pattern and ref length.
- A pattern starting with `!` excludes. Order: if any `!` pattern matches the ref is skipped, whatever its position in the list; otherwise the ref deploys when a positive pattern matches; a list of only `!` patterns allows every other ref.
- A branch pattern replaces the single branch match with the matching branches of the same repository. It never admits tags, `refs/pull/` refs, other refs, or pushes for another repository. A tag pattern only narrows which tags deploy. While a branch pattern is set, the background poller skips the source, since one polled head cannot stand for many branches. Only webhooks trigger.
- Branch deploys come first: when branch deploys are on and a pushed branch is eligible for one, it gets its own branch environment and the trigger pattern is not consulted. Keep the branch deploy patterns and the trigger branch pattern disjoint.
- A ref longer than the `git.trigger_ref_max_bytes` runtime setting, not valid UTF-8, or containing control characters never matches. `git.trigger_patterns_max`, `git.trigger_pattern_max_length` and `git.trigger_pattern_list_max_bytes` (total bytes of one list) cap a list, which bounds the matching cost of every push; an invalid list is rejected with a 400 when saved.
- A skipped push answers 200 with the reason in the webhook delivery log and does not deploy. Path filters, the CI gate, protected environments and freeze windows still apply to a push that matches. Every change writes an audit row with the pattern text.

## Next steps

<CardGroup cols={2}>
<Card title="Getting started" href="/getting-started">

Deploy your first app with an `app.yaml`.

</Card>
<Card title="Deploying apps" href="/deploying-apps">

Secrets, environment setup, rollouts and rollbacks.

</Card>
<Card title="Managing databases" href="/managing-databases">

Database configuration and backups.

</Card>
<Card title="Git integrations" href="/git-integrations">

Branch, push versus release trigger, and webhooks. None of that lives in `app.yaml`.

</Card>
</CardGroup>
