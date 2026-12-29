---
title: "Coolify and Dokploy migration details"
sidebarTitle: "Coolify and Dokploy"
description: "What the older migrate coolify and migrate dokploy commands add: build settings, webhooks, node map, Compose staging, resume and undo."
"og:url": "https://docs.levelrail.com/migration-reference-coolify-dokploy"
---

Details for the [Coolify](/migrate-from-coolify) and [Dokploy](/migrate-from-dokploy) guides.

## Which command does what

| Command | What it does | Use it for |
| --- | --- | --- |
| `import apps` | Server-side session: apps staged stopped and unrouted, env and secrets, git source with build type and paths, verify, guided cutover, rollback. Apps only | The guides' main path |
| `import platform` | Creates apps and databases in one run. Apps are not staged | Creating databases, or a one-shot import |
| `migrate coolify`, `migrate dokploy` | Older client-side path. Writes `app.yaml` files, or creates apps with `--apply`. Its file and `--apply` modes leave out databases, volumes and scheduled tasks | Extra settings listed below |

Build settings beyond the git source, webhooks, `--node-map`, Compose staging, file storages and the resume and undo journal belong to `migrate coolify` and `migrate dokploy`. `import apps` does not do them. Pick one path per app, so you do not create it twice.

```bash
levelrail-cli migrate coolify --url https://coolify.example.com --token "$COOLIFY_TOKEN" --dry-run
levelrail-cli migrate dokploy --url https://dokploy.example.com --token "$DOKPLOY_TOKEN"   # writes files and a report, creates nothing
```

A token passed with `--token` is visible in the process list while the command runs.

## Coolify: what `migrate coolify` carries

- **Database contents** are copied by a separate step ([database copy](/migration-reference#step-2-copy-database-data)).
- **Volume contents** are copied by `rsync` commands you run.
- **Images built on the Coolify host** are not visible to the API. A [Docker snapshot or SSH import](/migration-reference#move-images-built-on-the-old-host) can move them.
- **Git-built apps** need a build. A private repository needs credentials.
- **Old database hostnames** in env vars are only rewritten through a mapping you confirm.
- **Secrets the token could not read** are skipped and flagged.
- **Build settings** move with `migrate coolify`: base directory, Dockerfile path, static build command and publish directory, start command, pre and post deployment hooks, and build-time variables (stored as secrets with build access). With `--apply`, a repository given as a full URL is connected with those settings; a private one still needs credentials.
- **Basic auth, `www` redirects, preview deployments and common proxy labels** (`redirectscheme`, `redirectregex`, `stripprefix`, `headers`) are translated into ingress settings on `--apply`: a placeholder basic auth credential (never shown, set the real one with `domains basic-auth set`), a canonical redirect, forwarder and header rules, and previews on with the default policy (gated when the source used basic auth). Until basic auth is set the app is public, and file mode sets nothing. Unknown label keys stay as manual items with the reason. Apps that shared a custom docker network are listed with their peers; no connection is created automatically.
- **Git webhooks**: pass `--create-webhooks` with `--apply` to register one push webhook per git-sourced app after it is created. It is off by default because it writes to your git host. A hook is only created when the repository URL is https and its scheme, host and port match an authorized git connection (GitHub App, GitLab, Gitea or Bitbucket), and it goes through the existing `apps git-source register-webhook` route with your own token. The control plane generates the webhook secret, which is never printed or written to the report. A re-run does not add a second hook. Every app that is skipped gets the reason, and a failure on one app does not stop the others. Without `--apply` the report lists what would be created and writes nothing to the git host. `APP_MIGRATE_WEBHOOK_LIMIT` (default 200) caps hooks per run and `APP_MIGRATE_REPO_URL_MAX_LEN` (default 2048) caps the accepted repository URL length.
- **Multi-server instances**: pass `--node-map source-server=node,other=node2` to put each app on the named node. An unmapped server keeps its apps on the control plane node with a finding, and an unknown or ambiguous node name stops the run before anything is created. Placement needs a token with the root ability, checked first.
- **Extra ports, raw host port mappings, other custom labels, tags, the Node version pin, webhooks and backup schedules** are called out as needs attention or planned items. Nothing is dropped without a row in the report. See the [gap report](/coolify-exit-gap-report).

## Coolify: services, Compose apps and files

- Coolify one-click services are not created as apps. `migrate coolify` reads each service's compose file and env, translates its `SERVICE_` magic variables and stages the result as `compose.yaml` under `--stage-dir` (default `./migrated/compose`), with hosts under `--domain-suffix`. Nothing is deployed. Review the file, then deploy it with `levelrail-cli compose deploy`. The file and `--apply` modes stage services. The dry-run and verify reports list them as skipped. See [one-click services to Compose](/coolify-service-to-compose). Staging is pending run against a real Coolify instance.
- Coolify Docker Compose applications (the `dockercompose` build pack) are staged like one-click services: one `compose.yaml` under `--stage-dir` with magic variables and generated secrets resolved, plus `stack.env` (mode 0600) when env values were requested. A file that sets `privileged`, host networking, host `pid` or `ipc`, `cap_add`, `devices` or mounts the Docker socket stays blocked with the same reason a manual [compose deploy](/compose-apps) gives. Compose text and secret values never appear in the report.
- File storages are copied as app files at their mount path with identical bytes. Unsafe paths (relative, `..`, backslash, control characters) are refused with the reason. Content is copied only with `--include-secret-values` (otherwise the report lists each path and size), and a secret-looking file is set through the encrypted store. In file mode they are written under `<out-dir>/<app>.files/` with owner-only permissions.
- TLS certificates, DNS records, deploy history, logs and metrics. Certificates are issued here on first use.
- ClickHouse, KeyDB and Dragonfly databases are created empty as managed databases, like the other engines. A Dragonfly version is kept only when the source pins a full `vX.Y.Z` tag, and a KeyDB version only for an exact `eqalpha/keydb` release tag, otherwise the newest supported one is used. Copy the data with the printed `migrate db-copy` command, or with the engine's own dump tool and the [restore tools](/backups-and-storage) where the copy step does not support the engine.

## Dokploy: what is imported

| Item | Result |
| --- | --- |
| Applications | Image apps (`docker` source), git apps (GitHub, Bitbucket, custom git URL, branch), build method (`dockerfile`, `static`, nixpacks and buildpacks become Railpack) |
| Port | The port of the first domain |
| Environment variables | The `env` text block parsed. Secret-looking names go through the encrypted secrets store |
| Domains | The domain list |
| Volumes | Volume and bind mounts |
| Replicas, memory and CPU limits | Imported |
| Preview deployments | The preview limit becomes the app's preview policy maximum on `--apply`. The wildcard host, auto deploy off and clean cache are reported as review items |
| Redirect rules | A rule whose regex starts at the app's first domain and whose replacement is an absolute http or https URL becomes a forwarder rule on that domain on `--apply`. Anything else is listed as a review item |
| Basic auth | Only the fact that it was on. `--apply` gates each domain with a random placeholder password that is never shown; set the real one with `domains basic-auth set`. The source password is never read |
| Pre and post deploy commands | Carried over as deploy hooks when the command is one line and holds no inline secret or env value. A static site has no container, so they are reported instead |
| Extra published ports | Reported as a review item, they are not routed |
| Health check | Only when it is a curl or wget style HTTP probe |
| Databases | PostgreSQL, MySQL, MariaDB, MongoDB and Redis, created empty with the major version from the image tag |

## Dokploy: what `migrate dokploy` adds

- **Git webhooks**: pass `--create-webhooks` with `--apply` to register one push webhook per git-sourced app after it is created. It is off by default because it writes to your git host. A hook is only created when the repository URL is https and its scheme, host and port match an authorized git connection (GitHub App, GitLab, Gitea or Bitbucket), and it goes through the existing `apps git-source register-webhook` route with your own token. The control plane generates the webhook secret, which is never printed or written to the report. A re-run does not add a second hook. Every app that is skipped gets the reason, and a failure on one app does not stop the others. Without `--apply` the report lists what would be created and writes nothing to the git host. `APP_MIGRATE_WEBHOOK_LIMIT` (default 200) caps hooks per run and `APP_MIGRATE_REPO_URL_MAX_LEN` (default 2048) caps the accepted repository URL length.
- **Backup destinations and schedules**: each Dokploy S3 destination becomes a backup target with the same name (lowercased), endpoint, region and bucket, and each database backup schedule becomes the backup schedule of the database with the same name on Levelrail, keeping its cron and its keep-latest count as `--retain`. The keys are used only with `--apply` and `--include-secret-values`: they go straight into the normal backup target create call, which stores them encrypted, and are never printed, written to the report or journaled. Without both flags, or when Dokploy returns masked keys, the target is reported `needs_secret` with the `backup-targets create` command to run. A target or schedule whose name already exists on Levelrail is skipped with a warning, never overwritten. Imported schedules start paused; pass `--enable-backup-schedules` to keep the ones that were on in Dokploy running. Bucket names must follow the S3 naming rule; anything else is reported for review. Endpoints must be https and are checked against the import network policy (`APP_IMPORT_ALLOW_PRIVATE_NETWORKS`, `APP_IMPORT_ALLOW_LOOPBACK`); the control plane connects to the endpoint from its own network, so confirm each one before enabling schedules. Levelrail keeps one schedule per database, so a second Dokploy schedule on the same database is reported, not imported. A schedule whose database is not on Levelrail yet is reported with the `backups schedule set` command to run after the database moves. `APP_MIGRATE_BACKUP_LIMIT` (default 200) caps destinations plus schedules per run.
- **Notification providers**: each Dokploy provider becomes an alert channel with the same name (lowercased). Slack, Discord, Telegram, email, Gotify, ntfy, Lark and Pushover map onto the channel kind of the same name and a custom webhook becomes a `generic` channel. Webhook URLs, bot tokens and app tokens are read from Dokploy only on `--apply` with `--include-secret-values`, in a separate call, and go straight to the normal channel create call; they never appear in the report, the plan or the journal. Without them the channel is reported `needs_secret` with a `channels create` command that holds placeholders only. Every URL must be https, carry no user info and resolve outside internal ranges (`APP_IMPORT_ALLOW_PRIVATE_NETWORKS` relaxes that), and the channel create endpoint applies its own checks on top. Email channels send through this server's SMTP settings; the Dokploy SMTP server and password are not read, and only the first recipient is imported. Channels are created disabled so a migration cannot start sending alerts; pass `--enable-imported-channels` to create them enabled. An enabled channel receives broadcast notices (key rotation reminders, maintenance and update notices) right away, with no routing needed. If the server returns a channel enabled although disabled was requested, the import deletes it and reports the step failed. A name that already exists is skipped with a warning, never overwritten. A custom webhook with extra headers, a blank or symbols-only name and kinds with no match here (listed as unsupported with the reason) need a manual step. The per-run cap is `APP_MIGRATE_BACKUP_LIMIT`, shared with backup imports.
- Multi-server installs: pass `--node-map source-server=node` (the Dokploy server name or id) to put each app on the named node. An unmapped server keeps its apps on the control plane node with a finding, and an unknown or ambiguous node name stops the run before anything is created. Placement needs a token with the root ability, checked first.

- Database contents and volume contents, see [data copy](/migration-reference#step-2-copy-database-data).
- Git apps do not build by themselves: connect the repository and run a build.
- Enabled Dokploy application schedules become scheduled jobs. Disabled ones are listed with the `jobs create` command to run. Compose and server schedules are listed only, and a schedule timezone is not carried over.

## Dokploy: Compose stacks

`migrate dokploy` imports each raw compose stack as a [compose app](/compose-apps). The compose file is checked with the same validation a manual compose deploy runs, so a stack with `privileged`, host networking, host `pid` or `ipc`, `cap_add`, `devices` or a Docker socket mount stays blocked with that reason. A ready stack is staged as `compose.yaml` under `--stage-dir` (default `./migrated/compose`), with its domains and named volumes in the report. The stack env is split into secret and plain values. Without `--include-secret-values` only the names are reported; with it, all values go into `stack.env` (mode 0600), and the printed deploy command ends with `apps secrets set <app> --env-file stack.env`. A value spanning lines is never written and is reported instead. Files larger than `APP_IMPORT_COMPOSE_MAX_BYTES` (default 256 KiB) are refused. Dokploy file mounts on applications become app files at their mount path; unsafe paths are refused.

## Dokploy: backups and alert channels from the dashboard {#dashboard-extras}

The import page in the dashboard (Migrate, then Dokploy) shows the same backup and alert channel plan as `migrate dokploy`. For each S3 destination it lists the target name, provider, endpoint host, bucket and whether the source holds keys. For each database backup it lists the database, cron, retention and whether the schedule will run or stay paused. For each notification provider it lists the channel name, kind, whether the source holds a token and whether the channel will be enabled. Providers with no matching channel kind and items that need a review are listed with the reason.

Three switches control the apply step. All are off by default:

- **Include credentials** copies the source's storage keys and channel tokens to this instance. They go straight into the normal create calls and are never shown in the page, the response or the journal. It needs a token with `write:sensitive`.
- **Keep backup schedules running**: off, imported schedules are created paused. On, schedules that ran on the source keep running.
- **Create alert channels enabled**: off, imported channels are created disabled. On, enabled channels immediately receive broadcast notices.
**Backup target for imported schedules** puts every imported database's schedule on a target you already have, instead of the source destinations.

Targets, schedules and channels are created through the same API calls as a manual create, so the same abilities, team scope, validation and audit apply. A name that already exists is left unchanged. When no app or database is selected, the page imports backups and channels only.

After the apply, **Undo** removes what this run created. It removes an item only when it still reads back by its recorded id with the same fingerprint, and leaves anything changed since in place. The journal behind the button is kept in the page only: closing or reloading the page drops it, and undo is then done by hand.

## Resume or undo an --apply run {#apply-journal}

The same applies to `migrate dokploy`.

Every `migrate coolify --apply` run writes a journal: one entry per app with each step (created, git source, node, ingress, previews, secrets, files, webhook) and its outcome. The journal holds names, step states and a fingerprint of each created app. It never holds env values, secrets, tokens, passwords or connection strings. It is written with mode `0600`, atomically, and a lock file stops two runs from using it at once. The default path is under `~/.config/<cli>/migrate-journals/`; pick one with `--journal FILE`. The path is printed at the end of the run.

If the run stopped half way, continue it with the same flags:

```
levelrail-cli migrate coolify resume --journal FILE --url URL --token TOKEN [the same flags as the --apply run]
```

Resume skips steps that are done and retries failed ones. It never creates an app that already exists and was not created by this run, and it leaves an app alone if it changed on the target since the run.

To roll the run back:

```
levelrail-cli migrate coolify undo --journal FILE           # prints the plan, removes nothing
levelrail-cli migrate coolify undo --journal FILE --yes     # removes what the plan marks remove
```

Undo removes only the apps the journal records as created by that run, newest first, with your own token and the normal delete route, so protected environments and delete confirmations still apply. Apps that existed before the run are never touched. An app deployed since the run is listed and skipped unless you pass `--force`. An app whose fingerprint is missing or no longer matches (it changed since the run, or the run stopped before recording it) is always skipped unless you name it with `--force-app NAME`; `--force` never overrides that. Undo checks each app again right before it deletes it. Apps have no immutable id in the API, so the fingerprint is the app's shape (image, domains, port, node, volumes and similar, never env values): if someone deletes an app and re-creates one with the same name and shape, undo cannot tell them apart, so read the plan before passing `--yes`. An app holding volume data is skipped unless you pass `--include-data` and type the number of such apps to confirm; its volumes are then deleted with it. Undo refuses a journal that is a symlink or sits in a symlinked folder, readable by others, over `APP_MIGRATE_JOURNAL_MAX_BYTES` (default 4 MiB), written for another control plane, or with a name that is not a valid app name.

Imported alert channels are journaled by name, channel id and a fingerprint of kind, name, id, creation and update time, never with a token or URL. Undo deletes a channel only when that id still lists with the same fingerprint; when this token sees no channels, or not that id, undo reports that it cannot tell and removes nothing.

Imported backup targets and schedules are journaled by name, id, shape fingerprint (provider, endpoint, bucket, region) or cron, and state, never with keys. Undo clears the schedules and deletes the targets the run created only when they still read back by that id with the same shape or cron, and never touches ones that existed before. A target your token cannot see is reported as unknown, never as gone, and resume does not create it again.
