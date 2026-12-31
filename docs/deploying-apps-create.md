---
title: "Create an app on Levelrail"
sidebarTitle: "Create a Levelrail app from a template, a Docker image, a git repository, a Docker Compose file or a multi-service app.yaml."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-create"
---

## Create an app

There are four ways to create one. All four accept inline secret values (`--secret KEY=VALUE` on the CLI) that are encrypted as part of the same call, so a `{ secret: true }` variable declared in the spec needs no follow-up call.

The dashboard's **New** wizard offers an existing image, a git repository, and Docker Compose as step-one cards, plus templates. The multi-service `app.yaml` route starts from an existing app's **Services** tab.

### From a starter template

The **New app** page has a **Start from a template** button. Pick a starter (web service, static site, background worker, scheduled job, or build, test and deploy), answer its few parameters, and get validated files to commit. Parameters are checked before anything is generated, and the output is parsed with the same validators a deploy uses. The build, test and deploy starter also writes `.pipelines/release.yaml`.

```bash
levelrail-cli init --list-templates
levelrail-cli init --template web-service --param name=shop --param port=8080
```

`GET /api/v1/project-templates` lists the starters and `POST /api/v1/project-templates/{id}/render` renders one from `{"params": {...}}`, answering `422` with a per-parameter `fields` list when a value is invalid. Nothing is stored on the server.

### From an existing Docker image

Skips the build step. Send `image` and `port` to `POST /api/v1/apps`, or:

```bash
levelrail-cli apps create --name NAME --image IMAGE --port PORT [--replicas N] [--strategy rolling|recreate|blue-green]
```

Scale it later with `levelrail-cli apps scale NAME --replicas N`. In an `app.yaml`, a prebuilt-image service can be written as `image: traefik/whoami:v1.10` next to `replicas` and `strategy`.

In the dashboard, the **Docker image** card has an image picker that browses the built-in registry, a connected registry credential, or public Docker Hub (`GET /api/v1/dockerhub/search` and `GET /api/v1/dockerhub/repositories/{namespace}/{repo}/tags`). The plain text field always works too.

### Keep your data

A container starts empty on every deploy. Attach a named volume to each path the app writes to.

- **Dashboard:** **Storage**, then **Add storage**, in the image and git forms.
- **CLI:** `levelrail-cli apps create --name NAME --image IMAGE --port PORT --volume /data` (or `--volume NAME:/data`), later `levelrail-cli apps volumes attach`.
- **app.yaml:** `volumes: [{name: data, path: /data}]`

If an image already on the server declares a `VOLUME` with nothing attached, **Check before creating** and `levelrail-cli apps preflight NAME` warn about it.

### From a git repository

<img src="/assets/screenshots/app-source-light.png" alt="Levelrail Git source settings: provider tabs, build pack, and deploy trigger" className="block dark:hidden" />
<img src="/assets/screenshots/app-source.png" alt="Levelrail Git source settings: provider tabs, build pack, and deploy trigger" className="hidden dark:block" />

An app's **Source** tab connects a repository, picks the build pack, and sets the deploy trigger. BuildKit builds a Dockerfile, or Railpack builds it with no Dockerfile at all.

```bash
# Inside a git checkout, origin and the current branch are detected
levelrail-cli apps create --name NAME --port PORT --repo URL --image-repo REPO

# Or take one service from an app.yaml
levelrail-cli apps create --file app.yaml --service KEY

# Or detect the stack and write app.yaml for you
levelrail-cli init
```

To see what Levelrail would detect before creating anything, run `levelrail-cli apps analyze REPO_URL`: it prints the framework, build type, port, runtime version and environment variables together with the reasons behind each. The dashboard wizard shows the same reasons in a **Why** popover per field, and creates one app per package for a monorepo. See [Import a repository](/import-a-repo).

On the create form, **Check before creating** reports problems with the app as described, before anything is saved. **Import several repositories** takes one repository per line with an optional branch (default `main`): **Check** previews them, **Create apps** creates them (optionally with **Build and deploy after creating**), and **Retry failed** repeats the ones that failed.

Over the API this is `POST /api/v1/apps` with a `:pending` placeholder image, then `POST /api/v1/apps/{name}/builds`, which replaces the placeholder with the real tag when the build succeeds. `levelrail-cli apps builds trigger` does the second step.

<Note>
**One build per app at a time.** A second `POST .../builds` while one runs returns `409 Conflict` ("a deploy for this app is already running"). If the control plane restarts mid-build, the orphaned attempt is marked failed on the next startup, so it never blocks new builds.
</Note>

<Note>
**Disk preflight.** Before BuildKit starts, the control plane checks free space on the build context directory (and the local cache directory when one is configured). Below the floor, the build fails fast with "N bytes free, need at least M bytes". The floor is 1 GiB by default, set in MiB with `APP_MIN_BUILD_DISK_MB`. A path that cannot be read counts as unknown, not as a failure.
</Note>

#### Railpack and framework detection

When `build.type` is `railpack` (no Dockerfile), Railpack detects the framework from the repository. These providers are verified with a live build:

| Provider | Name shown |
| --- | --- |
| Node.js | `Node.js`, or `Next.js` when `package.json` depends on `next` |
| Go | `Go` |
| Java (Maven or Gradle, Spring Boot) | `Java (Spring Boot)` |
| Python (Django) | `Python (Django)` |

Ruby and PHP are also accepted, but only plan generation has been verified. They have not had a live build. Other providers Railpack detects (Rust, Deno, Elixir, static files, and so on) are rejected with an error instead of being attempted.

A Django app needs what `django-admin startproject` generates, plus a `requirements.txt` that lists Django and a production server such as gunicorn. Check the start command in the build log on the first deploy.

<Accordion title="How framework detection works without building">

The **Deploy from git** wizard checks what would be detected before you pick a build type, without building anything:

```bash
POST /api/v1/build/detect
{ "repo_url": "https://github.com/you/app.git", "ref": "main" }
```

The control plane makes a shallow single-branch clone (depth 1) into a temporary directory, with a 20 second timeout and a checkout size cap. It runs Railpack's provider detection, which only reads files such as `package.json`, `go.mod`, or `pom.xml`, then discards the checkout. No repository code is executed. A repository that matches none of the providers above, or cannot be cloned, answers `{"detected": false}` rather than an error, and the wizard falls back to its manual build-type tabs. `levelrail-cli build detect --repo-url URL` runs the same check.

The detected name is stored on the deploy attempt (`detected_framework`). It appears on the deploy detail page, in a `FRAMEWORK` column of `levelrail-cli apps deploys list`, and in `--output json`. `apps create` on the git path and `apps builds trigger` run the same detection first.

</Accordion>

### From a Docker Compose file

Each Compose service becomes its own `DesiredService` under one app, in one synchronous call. Each service gets its own deploy attempt.

```bash
levelrail-cli apps validate --file compose.yaml            # parse and validate locally, no API call
levelrail-cli apps deploy-compose NAME --file compose.yaml # POST /api/v1/apps/{name}/compose
```

In the dashboard, use the **Docker Compose** card. A multi-service app lists every sibling service, with its `depends_on`, on the **Services** panel.

<Accordion title="How Compose is translated, and what fails validation">

- **Magic variables.** `SERVICE_<KIND>_<KEY>` variables that need generated secrets are resolved and stored automatically. A compose file that bind-mounts a host directory needs the `root` ability on top of `deploy`.
- **Ports and volumes** accept the short form (`"8080:80"`, `web-data:/data`) and the long mapping form, so an upstream `docker-compose.yml` usually pastes in unchanged. UDP entries (`"53:53/udp"`) publish directly on the host, see [UDP published ports](/udp-ports). Port ranges and `tmpfs` or `npipe` mounts have no equivalent and are rejected.
- **`depends_on`** (list or map form) enforces start order. A dependent container is not created until every service it names has a running container. This matches Compose's own default (`service_started`): it waits for the container to exist and run, not for its health check. A dependency must name a real sibling, and a cycle fails validation rather than deadlocking the reconciler.
- **`pull_policy: always`** forces a fresh pull on every deploy, which suits mutable tags like `:latest`. The default is pull if absent.
- **`restart:` and `networks:`** parse but have no effect, because the reconciler alone decides whether a container runs and every service in an app shares one network. They come back as non-blocking `notices`, as does anything else that cannot be translated, such as a health check with no readiness-probe equivalent.

Validation fails, naming exactly what to remove, for:

- `deploy:` subkeys other than `replicas` and `resources.reservations.devices` (GPU reservations). The rest of the Swarm-specific `deploy:` surface (`mode`, `placement`, `restart_policy`, `update_config`, and so on) has no meaning outside a Swarm cluster.
- Top-level `secrets:` and `configs:`, and a service's own `secrets:` or `configs:` references. Move the value into the app's env vars or Levelrail secrets.

</Accordion>

### From a multi-service app.yaml

```bash
levelrail-cli apps deploy-spec NAME --file app.yaml --repo-url URL --ref REF
```

`POST /api/v1/apps/{name}/deploy-spec` builds and deploys each service in `services:` in key order, under one app. It is synchronous per service, and one service's build failure does not stop the others. The response is `207 Multi-Status` when at least one service failed. Unlike Compose, it records no per-service deploy attempt yet, so the response is the only record of what happened. The dashboard form is on an existing app's **Services** tab.

Every field of the spec is in the [app.yaml reference](/app-spec-reference).
