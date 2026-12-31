---
title: "Configure an app"
sidebarTitle: "Save semantics, pending changes, environment variables, secrets, health checks, resource limits and outbound network rules for a Levelrail app."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-configure"
---

## Change configuration

### Save semantics

<Warning>
`PUT /api/v1/apps/{name}` changes only the top-level fields the body carries. An omitted field keeps its stored value. An explicit empty value (`[]`, `{}`, `""`) or `null` clears it. Nested objects such as `health` or `resources` are replaced whole when sent.
</Warning>

| Field | Omitted | `[]`, `{}` or `null` |
| --- | --- | --- |
| `image`, `port` | kept | rejected, except `port: 0` on a service stored without one |
| `bind_address`, `strategy`, `replicas` | kept | reset to the default |
| `host_port`, `published_ports`, `domains`, `env`, `labels`, `command` | kept | cleared |
| `resources`, `health`, `hooks` | kept | cleared (a compose `restart` policy survives) |
| `secret_env`, `vault_env` | kept | `[]` or `{}` clears, `null` keeps |

A body with only `{"env": {"MODE": "dev"}}` changes the env and nothing else. A GET followed by an unchanged PUT is a no-op: the container is not recreated.

Field names are matched the way Go's JSON decoder matches them (case-insensitive, with Unicode case folding), so a key spelled with a different case or a look-alike letter still counts as sent and is not filled from storage.

A save also keeps the stored settings a body cannot express: volumes, bind mounts, database env, registry credential, pull policy, dependencies, the pinned image ID, and `template_id`. `entrypoint` is kept when left out, and `[]` clears it. `template_id` is response-only: a client cannot set or change it, it is recorded when an app is deployed from a catalog template. Secret values are never accepted here (a body with `secrets` is rejected). Use `PUT /api/v1/apps/{name}/secrets/{key}`.

Fields with their own endpoints cannot be moved by an ordinary edit: `node_id`, `project_id`, `environment_id`, `storage_target_id`, `suspended`, `database_attachment`, and `log_drain`. An edit can never silently move an app between nodes or projects.

### Pending changes

<Note>
Changing env vars or secrets does not touch the running container until it restarts.
</Note>

Levelrail records what each container was created with (short hashes of env and secret values, plus port, command, entrypoint, and labels) and flags the difference until a restart lands. The dashboard shows an amber **Environment changes pending restart** banner on the Overview page with a one-click restart.

`GET /api/v1/apps/{name}/pending-changes` returns `{ pending, changes: [{ kind: env | secret | config | shared, keys, since }], apply_action }`, with key names only and never values. Rotating a secret counts as a pending `secret` change. `shared` names variables and secrets the app takes from its organization, project, environment or an integration; they are named once the running release was started by a version that keeps its settings, before that the entry has no names. Resources and health checks apply live and are not listed. `POST /api/v1/apps/{name}/apply-pending` restarts the app and returns 202. For a container created before this tracking existed, only the `env_dirty` flag is known.

From the CLI, `apps status NAME` prints a "pending changes" line, and `apps env import` and `apps secrets set` print "N changes pending". Apply them with `levelrail-cli apps apply NAME`, or pass `--apply` to the command that made the change. The MCP tool is `get_app_pending_changes`.

In a protected environment the answer also has `released`: when the running settings were released, what waits, and whether you may release it with a start. See [Released settings and saved changes](/environments#released-settings-and-saved-changes).

To apply every app that waits, run `levelrail-cli apps apply --all`. It lists each app with the names that wait (never values) and since when, asks for confirmation, then restarts them one at a time and waits for each to be healthy.

- `--dry-run` only lists. `--yes` skips the question and is required without a terminal. `--timeout` bounds each app (default `APP_RESTART_WAIT_TIMEOUT`, then 10m).
- It stops at the first app that fails, or whose health cannot be confirmed (an app from before change tracking). Run it again to continue.
- Apps in a protected environment are refused and listed. Apps with a rollout in progress are left alone.
- It exits non-zero when an app failed, was denied or could not be checked. `APP_APPLY_ALL_CONCURRENCY` (default 4) limits how many apps are read at once.
- Changes to shared variables are not seen as pending. Use `levelrail-cli shared-env set ... --apply` for those.

### App timeline

`GET /api/v1/apps/{name}/timeline?limit=50&before=<cursor>` merges recorded events (`restart`, `env_change`, `secret_change`, `config_change`, `scale`, `suspend`, `resume`, `freeze_override`) with deploy attempts (`deploy`, `rollback`, and `in_progress` for a running one), commit statuses Levelrail posted to the git forge (`commit_status`, from pipeline runs and MR or PR previews, with an optional `url` to the run or preview) and connection bindings (`connection_bound`), newest first. Status rows are kept for `retention.forge_status_days` (default 30, seeded from `APP_RETENTION_FORGE_STATUS_DAYS`). Each item has `id`, `at`, `kind`, `status`, `actor` (a user, `token:<name>`, or `system`), `title`, an optional `detail`, and for deploys `ref: { type: "deploy_attempt", id }`. Events carry env and secret key names and non-secret scalar from and to values only. Pass the previous page's `next_cursor` as `before`. CLI: `levelrail-cli apps timeline NAME`. MCP: `get_app_timeline`.

### Environment variables and secrets

<img src="/assets/screenshots/app-environment-light.png" alt="Levelrail app Environment tab with plain variables and secrets" className="block dark:hidden" />
<img src="/assets/screenshots/app-environment.png" alt="Levelrail app Environment tab with plain variables and secrets" className="hidden dark:block" />

For a few values, `levelrail-cli env set web KEY=VALUE` splits only at the first `=`, so values may contain `=`, spaces and quotes. To keep a multiline value (a PEM key, JSON) or a secret out of your shell history, read it from stdin with `KEY=@-` (once per call), or from a file with `KEY=@./key.pem`, `KEY=@/abs/path` or `KEY=@~/path` plus the `--allow-file-values` flag. Without the flag a path value is refused, so a CI script that passes an untrusted variable cannot upload a local file. One trailing newline is dropped, sources are limited to 64 KiB of UTF-8 text, and `KEY=@@text` is an escape that sets the literal `@text`. Any other leading `@`, such as `@oncall`, is stored as typed. Error messages name the key and path, never the content.

Plain variables can be bulk loaded from a `.env` file and exported again:

```bash
levelrail-cli apps env import NAME --file local.env --dry-run   # preview only
levelrail-cli apps env import NAME --file local.env
levelrail-cli apps env export NAME --out backup.env             # stdout without --out
levelrail-cli apps env diff staging production                  # keys only in one app, and changed values
```

A dry run prints one line per key. Nothing is saved:

```text
+ DATABASE_URL (new)
~ LOG_LEVEL (changed)
= PORT (unchanged)
! API_KEY (skipped, key is a secret)
dry run: nothing saved for app "web"
```

- The parser handles comments, an `export ` prefix, single and double quotes, multiline quoted values, inline ` # comments` on unquoted values, `=` inside values, empty values, and Windows line endings. When a key appears twice, the last one wins.
- Import prints each key as new (`+`), changed (`~`), unchanged (`=`), or skipped (`!`). Keys already set as secrets are skipped. Pass `--keep-existing` to leave keys that already have a different value alone. Changes apply on the next restart, or now with `--apply`.
- Export writes secret keys empty with a comment. Secret values are never exported.

Secrets are envelope encrypted, never returned in plaintext by the API, and injected into the container only when it is created:

```bash
levelrail-cli apps secrets set NAME DATABASE_PASSWORD "new-password"
levelrail-cli apps secrets set NAME --env-file local.env     # one secret per KEY=value line
levelrail-cli apps secrets list NAME
levelrail-cli apps secrets delete NAME KEY [--force]
levelrail-cli apps secrets lock NAME KEY --locked=true
```

- **Setting** declares the key as secret-backed on the app (the list `secret_env` shows). Deleting undeclares it. The value reaches the container on its next creation, so run `apps apply NAME` or pass `--apply`. The API is `PUT` and `DELETE /api/v1/apps/{name}/secrets/{key}`, with `?force=true` for a locked key. There is no batch endpoint, so a bulk import makes one call per key.
- **Locks** guard against accidental overwrites: a locked secret cannot be changed from the dashboard or CLI until unlocked (`POST /api/v1/apps/{name}/secrets/{key}/lock` with `{ "locked": true }`). A lock does not change how the value is stored. The dashboard marks it with a **Locked** badge, and unlocking asks you to confirm (**Unlock secret**).
- **Age.** Every secret records when it was last set, and is flagged stale at 90 days by default. `APP_SECRET_ROTATION_WARN_DAYS` changes the threshold cluster-wide. The dashboard shows "Set N days ago" and a **Needs rotation** badge, `apps secrets list` has `AGE` and `STALE` columns, and `levelrail-cli shared-env list --scope project|organization|environment --id ID` shows the same for shared variables. `GET /api/v1/system/doctor` includes a `stale_secrets` check across all apps and scopes.

#### The commit at build time

A build can stamp a version or a source map release with the commit being deployed. A Dockerfile opts in by declaring the argument:

```dockerfile
ARG LEVELRAIL_GIT_COMMIT
RUN echo "$LEVELRAIL_GIT_COMMIT" > version.txt
```

A static build (`build.command`) gets `LEVELRAIL_GIT_COMMIT` in the environment of the command without declaring anything. The value is passed only when it is a git commit SHA and the `deploy.system_env` runtime setting is on. A value you set in `build.args` wins. A Dockerfile without the `ARG` gets the same build args as before. The branch is not available at build time.

#### External secrets from HashiCorp Vault

A variable can resolve live from Vault instead of being stored in Levelrail:

```yaml
env:
  API_KEY: { vault: { path: myapp/config, key: api_key } }
```

`path` is the secret's path in Vault's KV v2 engine and `key` is the field inside it. `vault` is mutually exclusive with `from` and `secret` on the same variable. The field table is in the [app.yaml reference](/app-spec-reference#envvar-an-entry-under-env).

Configure the connection once for the instance, under **Settings, Vault**, with `levelrail-cli vault set`, or with `PUT /api/v1/settings/vault`. You need the Vault address, an auth method (`token` or `approle`), and a token or a role ID plus secret ID. The credential is envelope encrypted, write-only over the API, and never logged.

The reconciler reads the value from Vault immediately before it creates the container, with the same resolved-at-create, never-persisted trust model as `{ secret: true }`. If Vault is unreachable, not configured, or disabled, or the secret or field does not exist, the deploy fails with a clear error. The container never starts with the variable empty or missing.

An app created directly can add or remove a Vault variable at any time, from the **Environment** tab, with `levelrail-cli apps vault-env set NAME KEY --path PATH --key FIELD` (or `clear`), or with `PUT` and `DELETE /api/v1/apps/{name}/vault-env/{key}`. This touches no other field. On the **Environment** tab, **From Vault** takes the path and field (**Connect Vault** shows first when no connection exists), and **Remove reference** clears it.

### Health checks

An app has up to two probes, readiness and liveness. Readiness gates the cutover of a deploy. Liveness runs on every reconcile pass against a running container and restarts it after consecutive failures. A probe is an HTTP(S) request (`path`) or a command run in the container (`exec`). The full field table and the Compose `healthcheck:` translation are in the [app.yaml reference](/app-spec-reference#health-checks).

```bash
levelrail-cli apps health get NAME
levelrail-cli apps health set NAME --probe readiness --path /healthz --interval 5s
levelrail-cli apps health set NAME --probe liveness --exec "pg_isready -U app"
levelrail-cli apps health clear NAME [--probe readiness|liveness]
levelrail-cli apps health discover NAME    # probe well-known paths and report what each one did
```

Or edit the **Health** tab, or set `health:` in `app.yaml`. The dedicated endpoints are `GET`, `PUT`, and `DELETE /api/v1/apps/{name}/health`. On the wire, intervals and timeouts are `time.Duration` JSON (nanoseconds), and the dashboard converts to whole seconds. A probe is either absent or fully specified with a path or command, and the dashboard fills sensible defaults for blank fields.

<img src="/assets/screenshots/app-health-light.png" alt="App Health tab with restarts, CPU, memory and probe settings" className="block dark:hidden" />
<img src="/assets/screenshots/app-health.png" alt="App Health tab with restarts, CPU, memory and probe settings" className="hidden dark:block" />

### Resource limits

Four optional dimensions, each independent. A dimension you leave off runs unbounded:

| Field | Meaning | Format |
| --- | --- | --- |
| `memory_bytes` | Memory limit | Bytes |
| `nano_cpus` | CPU limit | Billionths of a core |
| `swap_memory_bytes` | Memory plus swap combined (Docker's `MemorySwap`) | Bytes, at least the memory limit when both are set |
| `cpuset_cpus` | Pin to specific cores | `"0-3"` or `"0,2"` |

Set them on the **Resources** tab, in `app.yaml`, or with `PUT /api/v1/apps/{name}`. Saving on the tab keeps the fields it does not show, such as GPU and shared memory. New limits are applied live: right after the save, they are pushed to every running replica through the Docker Engine API's `ContainerUpdate`, with no recreate. The response's `resources_applied_live` says whether the push reached at least one replica. With no container running, the values are saved and take effect on the next create, and the dashboard shows a "restart required" toast.

<img src="/assets/screenshots/app-resources-light.png" alt="Levelrail app resources tab" className="block dark:hidden" />
<img src="/assets/screenshots/app-resources.png" alt="Levelrail app resources tab" className="hidden dark:block" />

`GET /api/v1/apps/{name}/resource-recommendation` is a read-only, deterministic suggestion (`internal/rightsizing`, no LLM, never applied automatically). It looks at memory and CPU samples over a lookback window (7 days by default), computes p95 and p99 against the current limit, and checks recent logs for OOM-kill signatures. The result has a sample count, a `data_sufficient` and `confidence` pair, and a suggested limit with a plain-English reason. See it in the Optimise panel on the Resources tab, or run `levelrail-cli apps resource-recommendation NAME`. With the [resource advisor](/resource-advisor) beta on, the same suggestion arrives as an advisor finding you can apply after a preview.

### Outbound network (egress) allowlist

By default an app has unrestricted outbound access. Opting a service into an allowlist restricts its container to the declared `host:port` pairs. A reconciled sidecar enforces it and re-resolves each host on an interval instead of pinning an IP at deploy time.

```yaml
egress:
  mode: allowlist
  allow:
    - host: api.example.com
      port: 443
```

Or without editing the spec: `levelrail-cli apps egress set NAME --allow api.example.com:443`, then `apps egress get NAME`, and `apps egress clear NAME` to go back to unrestricted. The dashboard has an **Outbound network** card on the app's **Network** tab. DNS lookups and loopback traffic always stay open. After a deploy or restart there is a brief window before the sidecar finishes attaching where outbound traffic is unrestricted.
