---
title: "IaC resource kinds"
tag: "Experimental"
description: Each resource kind with a worked example and the rules that do not fit a field table. The field list itself is the generated reference.
"og:url": "https://docs.levelrail.com/iac/resources"
---

The field tables are in the [IaC reference](/iac/reference), generated from the schema. This page keeps one worked example per kind and the rules around it.

## Document format

A file holds one or more YAML documents separated by `---`. Every document has the same envelope:

```yaml
version: 1              # schema version, the only accepted value
kind: App               # Project, Environment, Tag, Database, App, Domain, LoadBalancer, Pipeline, AlertRule, CronJob
metadata:
  name: web             # unique per kind (see each kind below)
  labels: {}            # free form, for your own tooling; not stored
spec: {}                # kind specific
```

The [JSON Schema](https://github.com/glincker/levelrail/blob/main/docs/schemas/resources.schema.json) is also served at `GET /api/v1/apply/schema`. Point your editor at it for completion. Errors are reported with file and line: `infra/web.yaml:14: additional properties 'prot' not allowed (spec.service.prot)`.

An App's `spec.service` is the app.yaml service definition, validated by the same schema. The document schema embeds the app.yaml definitions unchanged, with two additions: an env value may be `{ secretRef: NAME }`, or `{ from: { database: NAME, field: url } }` to read a value from a Database (see [Database references](#database-references)).

Apply does not manage every app.yaml key. `routes`, `headers`, `static`, `processes`, `user`, `working_dir`, `runtime`, `workload`, `perNode`, `ordered`, `init`, `sidecars`, `budget`, `autoscale`, `images`, `next`, `canary`, `dependsOn`, `startAfter` and `health.selfHeal` are ignored with a warning that names them, shown in the plan, the apply output and the Git sync status. Shared memory, disk and network limits and the self-heal choice already saved on an app are kept by an update.

### Project

```yaml
version: 1
kind: Project
metadata: { name: shop }
spec:
  env: { REGION: eu }     # shared, non secret variables
```

### Environment

Environments belong to a project. Identity is project plus name.

```yaml
version: 1
kind: Environment
metadata: { name: production }
spec:
  project: shop
  protected: true
  env: { LOG_LEVEL: info }
```

### Tag

```yaml
version: 1
kind: Tag
metadata: { name: frontend }
```

Export prints every tag, including tags no app uses.

### NotificationChannel

Beta. Apply creates and updates channels, and never deletes one. Credentials are never written to a file:
`url` and `interactiveSecret` name a value you pass with the secret flag. Without a value the stored
credential is kept. A new channel, or a changed `type`, needs a value for `url` (except `webpush`).

```yaml
version: 1
kind: NotificationChannel
metadata: { name: ops }
spec:
  type: slack
  url: { secretRef: OPS_WEBHOOK_URL }
```

Other fields: `enabled` (default true), `project`, `messageTemplate`, `notifyDeviceLogin`,
`notifyDeviceLoginExpired`, `interactiveApprovals` and `interactiveSecret`.

### BackupTarget

Beta. Apply creates and updates targets, and never deletes one. Keys are never written to a file:
`accessKeyId`, `secretAccessKey`, `privateKey`, `privateKeyPassphrase` and `caBundle` each name a value
you pass with the secret flag. Without a value the stored key is kept. Fields you leave out keep their
current value. `encryptDumps` and `incrementalVolumes` are set only at creation.

```yaml
version: 1
kind: BackupTarget
metadata: { name: offsite }
spec:
  provider: r2
  endpoint: https://example.r2.cloudflarestorage.com
  bucket: backups
  accessKeyId: { secretRef: OFFSITE_KEY_ID }
  secretAccessKey: { secretRef: OFFSITE_SECRET }
```

A Database backup can name a target declared in the same files.

### DNSZone

Beta. The name is the domain. Apply creates a zone that is missing and adds or changes the listed
record sets. It never deletes a zone or a record, and records it does not list are left alone.

```yaml
version: 1
kind: DNSZone
metadata: { name: example.com }
spec:
  provider: cloudflare
  records:
    - { name: www, type: A, ttl: 300, values: ["203.0.113.2"] }
```

Export leaves out records the provider or the platform manages.

### Database

```yaml
version: 1
kind: Database
metadata: { name: main-db }
spec:
  engine: postgres
  version: "16"
  project: shop
  backup:
    target: offsite
    schedule: "0 3 * * *"
    retain: 7
```

`placement: { node: NAME }` puts a new database on a joined node. Apply never moves an existing database: a different node is a plan error, and you move it from the database page or the CLI.

Engine and version cannot change through apply: databases hold data, so a mismatch is reported as an error and you recreate it deliberately. Resources and public access are still managed with their own commands.

`backup` sets the scheduled backup of the database to an existing backup target, named in `target` (the target and its credentials are created outside the files). `schedule` is a cron expression in UTC. `retain` and `retain_days` are optional: left out, the server default or the live value stays. A target that does not exist is a plan error, so a bad name shows in `diff` and not at apply. Removing the block does not clear a live schedule; use the backup commands for that. Export writes the block when a schedule is set.

### App

```yaml
version: 1
kind: App
metadata: { name: web }
spec:
  project: shop
  environment: production
  tags: [frontend]
  service:
    build: { type: image, image: "ghcr.io/acme/web:1.2.3" }
    port: 3000
    domains: [app.example.com]
    replicas: 2
    strategy: blue-green
    resources: { memory: 512Mi, cpu: 0.5 }
    health:
      readiness: { path: /healthz, interval: 5s, timeout: 2s }
    env:
      LOG_LEVEL: info
      API_KEY: { secretRef: API_KEY }
      DB_PASSWORD: ${{ secrets.DB_PASSWORD }}
      DATABASE_URL: { from: { database: main-db, field: url } }
    volumes:
      - name: data
        path: /data
    jobs:
      - name: nightly-report
        schedule: "0 3 * * *"
        command: [node, scripts/report.js]
        timeout: 10m
```

An app runs a prebuilt image (`build.type: image`) or is built from a repository (see [Build from a repository](#build-from-a-repository)). `port`, `health.readiness` and `health.liveness` are applied as written. Host-path volumes are rejected with a clear error; a live app that has them keeps them when you apply, and the plan warns.

#### Build from a repository

`spec.source` names the repository, and `service.build` says how it is built: `dockerfile`, `railpack` (detects the language) or `static`.

```yaml
version: 1
kind: App
metadata: { name: shop-web }
spec:
  source:
    repository: https://gitlab.example.com/acme/shop
    branch: main
    connection: acme-gitlab
    trigger: push
    previews: true
    waitForCI: true
  service:
    build:
      type: railpack
      baseDirectory: apps/web
      watchPaths: ["apps/web/**"]
    port: 3000
```

| Field | Meaning |
| --- | --- |
| `source.repository` | The https, http or ssh address. A user name, token or password in it is rejected. |
| `source.branch` | Branch to build. `${{ env.NAME }}` works here. |
| `source.connection` | Name of a git account you connected in the dashboard or CLI. Its login is used only for a repository on the same host. Instance admins only. |
| `source.trigger` | `push`, `release` or `manual`. |
| `source.previews`, `waitForCI`, `requiredChecks`, `branches`, `tags`, `dependencyFilter`, `submodules`, `lfs`, `reportStatus` | The settings of the app's Source page. |
| `build.baseDirectory` | The folder of the app inside the repository. |
| `build.path` | The Dockerfile, or the folder of a static site, relative to `baseDirectory`. |
| `build.watchPaths`, `build.watchPathsIgnore` | Which changed files start a build, relative to the repository root. |

- The first apply creates the app, connects the repository, registers the push webhook and starts the first build. The app runs once that build succeeds. With `--no-deploy` no build starts.
- A later apply starts a build only when the repository, the branch or a build setting changed. In a protected environment the change is saved and takes effect with the next approved deploy.
- An optional field you leave out keeps its live value. The plan does not compare the image, because builds own it.
- Changing the repository of a live app, or moving a live image app to a repository, is marked on the plan line. The access saved for the old repository is removed.
- The token that applies needs `write:sensitive` and `deploy` on the app. The plan says so before anything is created.
- `build.args` and `build.secrets` are not stored for a connected repository and are rejected. An app built from a compose file or as several services is not described by an App document.
- An export writes `source` back without any login, and applying that export changes nothing.

#### Vault references, GPUs and snapshots

`{ vault: { path: PATH, key: KEY } }` as an env value reads it from the Vault configured on the server when the container is created. Only the path and key are stored. A path outside the allowed prefixes needs root. A live Vault reference that the files leave out is kept, also with `--prune`.

`service.resources.gpu` takes `all`, a count, or `{ count, devices }`.

`spec.preDeploySnapshot` sets the backup taken before each deploy: `mode` is `off`, `on` or `require`, and `target` is the name of an existing backup target. Leave the block out to keep the live policy. Lowering the mode is marked on the plan line.

```yaml
version: 1
kind: App
metadata: { name: trainer }
spec:
  preDeploySnapshot: { mode: "on", target: offsite }
  service:
    build: { type: image, image: "ghcr.io/acme/trainer:1.0.0" }
    port: 8000
    resources: { memory: 8Gi, gpu: 1 }
    env:
      HF_KEY: { vault: { path: kv/data/trainer, key: hf_key } }
```

`egress` sets an app's outbound allowlist (`mode: allowlist` with `allow` entries of `host`, `port` and optional `port_end`). Omit the block to leave the live policy unmanaged, or write `egress: {mode: open}` to remove it. Removing or widening a live policy is a plan error unless the apply uses `allow_weaken` from a human root session.

#### Database references

`{ from: { database: NAME, field: FIELD } }` points an env var at a Database's connection details. `field` is one of `url` (the default), `host`, `port`, `username`, `password` or `database`. The app.yaml string form `{ from: main-db.url }` is accepted too.

The value is never read by apply. Apply records the reference (the same connection the dashboard's Connect button makes), and the control plane fills in the value when it creates the container. So the files, the plan, the plan hash and stack revisions only ever hold `main-db.url`, never the password or the URL. The database must exist or be declared in the same files; the plan shows the reference as `connections.DATABASE_URL: main-db.url` and lists the database under `dependsOn`, and databases are always applied before apps. If the live app also has a literal or secret value under the same name, the plan warns so you can remove it.

#### Volumes

`service.volumes` lists named volumes (`name`, `path`). Apply matches them by name through `PUT /api/v1/apps/{name}/volumes`: a new name is attached, a changed path is updated, and the plan shows `volumes.data: /data`. Host-path bind mounts are rejected, so the files can never mount a host directory. Volumes that the files do not list are kept, and detached only by prune on an app the source manages. Detaching never deletes the Docker volume or its data; deleting data is a separate, explicit action. Mounts are fixed when the container is created, so a volume change restarts the app unless `--no-deploy` is set, and the app shows a pending config change until then. An app document without a `volumes` key never touches the app's volumes.

#### Published ports and restart

`service.published_ports` binds ports straight on the host beside the routed `port`, for UDP services such as DNS or WireGuard. Each entry is `container_port`, `host_port` and `protocol` (`tcp`, the default, or `udp`), the same shape as app.yaml and the API. A port out of range, a protocol other than tcp or udp, or the same host port and protocol twice is rejected before the plan. Apply runs the same host port admission as `POST /api/v1/apps`: a port another app already publishes, a reserved port, or a service placed on a remote node fails the apply with the API's own message, and nothing is saved for that app.

`service.port` may be left out when the service has at least one `published_ports` entry (a UDP-only DNS or VPN app). A service with `domains` still needs a `port`, since the proxy routes HTTP to it, and a service with neither a `port` nor `published_ports` is rejected.

`service.build.registryCredential` names an existing registry credential used for private pulls. It is a reference only, never a secret value, and credentials are not a managed kind: create one first with `registry-credentials create`. A name the control plane does not list fails the plan with `registry_credential_not_found`. Changing the name is drift and shows as an update, and removing the line clears the credential. An export writes the name back.

`service.dns.names` (beta) lists extra internal names under the mesh zone that resolve like the app name, for example `[shop, www.shop]`. Lowercase letters, digits and hyphens only, no wildcards, and no name another app uses. It needs the runtime setting `dns.internal_names_enabled`; limits come from the `dns.internal_*` settings. An app document without `dns` leaves the live names alone; `names: []` clears them. A name taken by an app outside the files is refused at apply with `dns_name_conflict`.

`service.restart` takes `no`, `on-failure` or `on-failure:N` for a service that runs to completion (a migration or seed job), and `always` or `unless-stopped`. The plan shows changes as `publishedPorts` and `restart`, an out-of-band change to either is drift, and revisions and rollbacks keep both. An app document without `published_ports` or `restart` leaves the live values alone; `published_ports: []` clears the ports.

```yaml
version: 1
kind: App
metadata: {name: dns}
spec:
  service:
    build: {type: image, image: "ghcr.io/acme/dns:1.0.0"}
    port: 8080
    published_ports:
      - {container_port: 53, host_port: 53, protocol: udp}
      - {container_port: 53, host_port: 53, protocol: tcp}
```

#### Rollout policy

`service.rollout` sets `max_surge`, `max_unavailable` and `min_available` (each an integer such as `2` or a percent such as `25%`). Apply saves it through `PUT /api/v1/apps/{name}/rollout`, the same policy a spec deploy and `levelrail-cli rollout status` read, and export prints it back. The plan shows `rollout.min_available: 1 -> 2`. Fields left out inherit the `APP_ROLLOUT_*` env defaults. An app document without a `rollout` key never touches the saved policy; `DELETE /api/v1/apps/{name}/rollout` returns an app to the defaults.

#### Inline files

`service.files` lists text files written into the container (`path`, `content`, optional `mode`). Apply sets each one through `PUT /api/v1/apps/{name}/files` and removes live files the list omits, so a declared list owns the app's non-secret files; export prints them back. Secret files are rejected in documents, because their content would sit in git: set them from the dashboard or CLI, and apply leaves them alone. Files are fixed at container create, so a change restarts the app unless `--no-deploy` is set. An app document without `files` never touches them.

The heartbeat monitor is not part of an App document yet; manage it from the dashboard, CLI or API.

#### Scheduled jobs

`service.jobs` is the app.yaml jobs list. Apply matches jobs by name: a new name is created, a changed one is updated in place (its run history is kept). Jobs created in the dashboard or CLI that the files do not list are kept, and removed only by prune on an app the source manages. A job that the app's own app.yaml declares is left alone with a warning, so each job has one owner. An app document without a `jobs` key never touches the app's jobs.

### Domain

Adds a hostname to an app and, optionally, manages every proxy setting it has. It is additive with the App's own `domains`, and a hostname can belong to one app only. Export folds hostnames into each App's `service.domains` and prints a Domain document only for a host that has a setting of its own.

```yaml
version: 1
kind: Domain
metadata: { name: www.example.com }
spec:
  app: web
  redirects: { forceHttps: true, trailingSlash: remove, lowercaseHost: true }
  headers:
    response:
      - { set: X-Frame-Options, value: DENY }
    request:
      - { remove: X-Debug }
    security: { hsts: true, contentTypeOptions: true }
```

To send a whole host elsewhere, use `redirect: { to: "https://example.com", status: 308 }` (301 by default).

The other sections use the same fields as the domain page:

| Section | What it manages |
| --- | --- |
| `accessGate`, `basicAuth` | sign-in with control plane accounts or your own auth service, or one shared password |
| `firewall`, `shield`, `geo` | web firewall and rate limit, abuse protection, country rules |
| `tls` | `mode: auto`, or `mode: custom` with your own certificate |
| `limits`, `tuning`, `cache` | body size and timeouts, streaming and compression, edge cache rules |
| `routes` | path rules to another app, an external address or a redirect; the first match wins |
| `errorPages`, `noindex` | pages for ingress errors, and hiding the host from search engines |

```yaml
spec:
  app: web
  firewall: { mode: block, rateLimitRps: 20, rateLimitBurst: 40 }
  basicAuth: { username: team, password: { secretRef: SITE_PASSWORD } }
  routes:
    rules:
      - { match: { kind: prefix, path: /api }, action: app, app: api, stripPrefix: true }
  limits: { maxBodyBytes: 104857600 }
```

- A new host with protections is attached by its Domain item, not by the App. When a protection cannot be stored, the host is taken off again.
- Passwords, certificates and keys are only ever a `secretRef`. Supply the value with the secret flag when you first apply; without a value a stored one is kept. Changing sign-in or certificates needs a root caller.
- A path rule can reach an app of the same project that you are allowed to change. External addresses must not be private, loopback or metadata addresses.
- Removing or loosening sign-in, the firewall, abuse protection, country rules, request limits, security headers, CORS or the https redirect is a weakening change. The plan refuses it unless a person approves the stack apply with `allow_weaken`. A new address for an external auth service counts too, because visitor sign-in requests are sent there.
- `levelrail-cli export --domain HOST` prints the document of one host. "Copy as code" on the domain page shows the same.

Rules for every section:

- A section you leave out is not managed. Settings made in the dashboard stay as they are, and deleting a section from the file does not remove it, with or without prune.
- A section you include replaces the live one whole.
- `clear: true` removes it: `headers: { clear: true }`. For `tls` use `mode: auto`, for `noindex` use `false`.
- Header values that look like credentials are refused, also when they come from a variable.

### LoadBalancer

`metadata.name` is the app. The spec is the app.yaml `loadbalancer` block.

```yaml
version: 1
kind: LoadBalancer
metadata: { name: web }
spec: { algorithm: least_conn }
```

### Pipeline

```yaml
version: 1
kind: Pipeline
metadata: { name: ci }
spec:
  app: web
  enabled: true
  yaml: |
    version: 1
    jobs:
      test:
        image: golang:1.22
        steps:
          - run: go test ./...
```

The pipeline definition is validated with the same checks as `pipelines validate`, and issues point at the line inside your file. A pipeline synced from the repository cannot be changed here.

### AlertRule

```yaml
version: 1
kind: AlertRule
metadata: { name: high-cpu }
spec:
  app: web
  type: threshold
  metric: cpu_percent
  comparator: ">"
  threshold: 90
  for: 5m
  channel: ops          # a notification channel, by name
```

## Importing compose projects

`levelrail-cli import compose-ref [dir]` scans a directory for `docker-compose*.yml`, `compose*.yaml` and similar files. It is read only: nothing is written unless you pass `--write DIR`, and existing files are kept unless you also pass `--force`. The output is checked with the same loader `stack plan` uses before it is printed or written. It has two modes.

```bash
levelrail-cli import compose-ref ./myproject --stack shop                       # convert: one App per image service
levelrail-cli import compose-ref ./myproject --stack shop --write ./stacks/shop
levelrail-cli import compose-ref ./myproject --reference --write ./myproject    # reference: one App per compose file
```

- **Reference** (`--reference`): one App per compose file with `spec.compose.path`. The file is never copied, so there is one definition. See [Compose projects as code](/iac/compose). Needs the beta setting `iac.compose_refs`.
- **Convert** (default): prints Apps for every image based service. The compose file and the documents are then two definitions of the same app: keep one.
- Environment values are never read into the output. In convert mode every variable becomes a secret name listed in `SECRETS.md`; `env_file` contents are not read either.
- In convert mode a service with a `build:` context is skipped with a note, because the importer does not know its repository; declare it with [spec.source](#build-from-a-repository). Volumes, profiles, and command overrides are listed in `MIGRATION.md`, not emitted.
- Scanning stops at `LEVELRAIL_IMPORT_COMPOSE_MAX_DEPTH` folders (default 4), skips files over `LEVELRAIL_IMPORT_COMPOSE_MAX_BYTES` (default 1 MiB), and never follows symlinks.

Discovery by the `com.docker.compose.project` container label is not available yet.
