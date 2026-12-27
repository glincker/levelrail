---
title: "Hosted platform migration details"
sidebarTitle: "Hosted platforms"
description: "Concept mapping and edge cases for moving from Vercel, Render, Netlify, Cloud Run, Heroku and Railway."
"og:url": "https://docs.levelrail.com/migration-reference-hosted"
---

Details for the hosted platform guides. File readers for Fly.io, DigitalOcean, Railway, Render and more are in [importers](/iac/importers).

## Data and disks

Databases and volumes are created empty. Stop writes on the old side first. Restore into the same or a newer major version.

```bash
levelrail-cli databases import shop-db --in shop.dump
levelrail-cli apps stop my-web
levelrail-cli apps volumes import my-web data --in disk.tar.gz
levelrail-cli apps start my-web
```

For Heroku Postgres use [the hosted copy](/migration-reference#move-a-hosted-postgres-heroku).

## Vercel

`levelrail-cli import vercel` deploys a folder. `levelrail-cli import platform vercel --dry-run` reads projects, env keys, plain values and domains through the Vercel API (encrypted values come back as names only). `levelrail-cli import config` reads `vercel.json` offline and proposes an `app.yaml`.

| Vercel | Levelrail equivalent | Notes |
| --- | --- | --- |
| Project | An app, with one or more services | See [Deploying apps](/deploying-apps). |
| Git deploy on push | A git source with `trigger_mode: push`, from a GitHub, GitLab, Bitbucket, or Gitea connection | Provider connections are set up in the dashboard only. Path filters (`--paths`, `--paths-ignore`) exist. See [Git integrations](/git-integrations). |
| Build with framework preset | `build.type: railpack` (Node.js is a supported provider) or `build.type: dockerfile` | The "Deploy from git" wizard shows what Railpack detects before you build. Node.js, Go, Java (Spring Boot), Python, Ruby, and PHP are accepted. |
| `output: "standalone"` with your own Dockerfile | `build.type: dockerfile`, with `build.args` for `ARG` values | Use this when you need control over the image. You own the Dockerfile. Public-prefix env is passed to the build for declared `ARG`s, see the build-time section below. |
| Static export (`output: "export"`) | `build.type: static`, served by the embedded Caddy with no container | With `build.command` and `build.publish`, the control plane builds the site in a throwaway container, so `out/` does not need to be committed (see [static sites](/pages)). Without `build.command`, nothing builds: `build.path` (relative to the repo root, or to `build.baseDirectory`) is copied from the commit as it is, so the exported `out/` directory must be committed. `publish` replaces `build.path`. To build with your own image, use `dockerfile` or `railpack`. Deploy it with `apps deploy-spec <app> --file app.yaml --repo-url URL --ref main`, or `apps create --file`, which routes a static service through the same path. The spec forbids `port`, `host_port`, `bind_address`, and `hooks`. |
| Production and Preview environments | Optional environments inside a project. Apps are tagged with one. Promote copies only the image tag to a sibling app in another environment | Env vars stay per app, so a staging and a production app each keep their own. See [Projects and organizations](/projects-and-organizations) and [Promote details](/deploying-apps-promote-and-clone#promote-between-environments). |
| Environment variables | Env import (`apps env import --file`, sensitive keys go to secrets), encrypted secrets (`apps secrets set --env-file`), or Vault references | Import skips keys that are already secrets; `--all-secrets` and `--all-plain` override the split. Export never includes secret values. |
| Sensitive env vars | `apps secrets set`, envelope-encrypted and write-only | Never returned by the API after save. |
| Shared env vars | Shared env scoped to a project, organization, or environment (`shared-env set`) | See [Projects and organizations](/projects-and-organizations). |
| Preview deployments per pull request | Preview environments per PR, opt-in per app: `apps previews enable <app>`. Deployed as `<app>-pr-<number>`, torn down on close or merge | GitHub, GitLab, Bitbucket, and Gitea. The preview domain is `pr-<number>.<app>.<primary-domain>` and needs a control-plane primary domain. Branches get their own stable URL through [branch deploys](/preview-environments#branch-deploys). See [Git integrations](/git-integrations#preview-environments). |
| Preview-only env values | `apps preview-env set`, and branch-scoped `apps branch-env set` | Single-service previews only. |
| PR comment with preview URL | A PR comment and a `levelrail/preview` commit status, when `apps previews pr-status enable` is on | One comment per PR, kept up to date. |
| Deployment protection | Protected environments and deploy approvals | Deploy approvals are labeled stable in [feature status](/feature-status). |
| Domains | `domains:` in the app spec, or `apps domains add`. Caddy routes by `Host` and handles TLS | Point an A or AAAA record at the server. See [Domains and ingress](/domains-and-ingress). |
| `www` to apex redirect | Add `www` to the app's domains, then `domains redirect set <app> www.example.com --target https://example.com` (301, 302, 307 or 308), or `domains redirects canonical <app> example.com www-to-apex` to attach www and redirect it in one step | The target must be an absolute URL. A bare origin target keeps the request path and query; a target with its own path always redirects there. |
| Automatic HTTPS | Caddy internal issuer by default (self-signed), or real ACME once enabled in settings | ACME has one recorded live run on a public VPS, with renewal and wildcards not yet verified. Bring-your-own certificate is also supported. |
| Instant Rollback | `apps deploys rollback-to <app> <deploy-id>` (pinned by digest), `apps rollback <app> --image <tag>` for a tag listed by `apps images <app>`, the dashboard's per-deploy Rollback button, and auto-rollback on crashloop | Prior images are pinned so garbage collection cannot remove a rollback target. Take the deploy id from `apps deploys list <app>`. |
| Cron Jobs | Scheduled tasks: `apps scheduled-tasks create`, with a 5-field cron expression and an argv command run inside the running container | Not an HTTP call. To trigger a route, the command must use something present in your image. `import config` translates a `vercel.json` cron into a command that tries `curl`, then `wget`, then `node`, and sends `Authorization: Bearer $CRON_SECRET` when the app env has `CRON_SECRET` (the value is read at run time, never written into the job). Set `CRON_SECRET` as an app secret. |
| Runtime and build logs | `apps logs`, `apps deploys logs`, a node-local log store with full-text search, and live build steps | See [Observability](/observability). |
| Firewall and rate limiting | Opt-in WAF (detect or block) and rate limiting per domain | See [Domains and ingress](/domains-and-ingress). |
| Maintenance page | Per-domain maintenance mode | Takes precedence over a redirect. |
| Vercel Postgres, KV | Managed databases (Postgres, Redis, and others) with scheduled backups | You dump and restore the data yourself. See [Managing databases](/managing-databases). |
| Team members and roles | IAM-style Allow and Deny policies and scoped tokens | See [Identity and access](/identity-and-access). |

### Build-time versus runtime env

`NEXT_PUBLIC_*` values are compiled into the JavaScript bundle during `next build`, so they must exist before the first deploy. Levelrail passes every literal, non-secret app env var whose name starts with a public prefix (`NEXT_PUBLIC_`, `VITE_`, `PUBLIC_`, `REACT_APP_`, `NUXT_PUBLIC_`, `GATSBY_`, `EXPO_PUBLIC_`) to the build:

- `build.type: railpack`: set the values as plain app env (`apps env import`), then deploy. Nothing needs to be committed. Secrets, references and vault values are never passed to a build.
- `build.type: dockerfile`: the same values are passed as build args when the Dockerfile declares `ARG NAME`; add `ARG NEXT_PUBLIC_X` and `ENV NEXT_PUBLIC_X=$NEXT_PUBLIC_X` before `next build`. Explicit `build.args` win. This also applies to push deploys.
- The build log has a `build env` line listing the key names passed (never values). If a variable is missing from the bundle, check that line first, then that the name has a public prefix and is not marked secret.
- A committed `.env.production` still works as a fallback. Changing a value needs a new build: a restart does not change the bundle.

Railpack starts the app with `npm run start`, so `next start` serves it. With `output: "standalone"` Next.js logs a warning that `next start` does not use the standalone output; the app still serves normally. The standalone output only matters for your own Dockerfile. `import config` reads `next.config.*` as text (it never runs it) and suggests `output: "standalone"` only when the file does not already set it.

### Cron recipe with a bearer header

`levelrail-cli import config` turns a `vercel.json` cron such as this one into a scheduled task:

```json
{ "crons": [ { "path": "/api/cron/daily", "schedule": "0 3 * * *" } ] }
```

The task calls the route over loopback on the app port and sends `Authorization: Bearer $CRON_SECRET` when `CRON_SECRET` is set in the container. The variable is read at run time, so the secret never appears in the job definition. The task tries `curl`, then `wget`, then `node`, and fails with exit code 127 if none exists in the image.

To write the same task by hand, set `CRON_SECRET` as an app secret, then create the task. The single quotes keep `$CRON_SECRET` unexpanded on the host. Pending run.

```bash
levelrail-cli apps secrets set my-site --env-file secrets.env
levelrail-cli apps scheduled-tasks create my-site --schedule "0 3 * * *" -- \
  sh -c 'exec curl -fsS -H "Authorization: Bearer $CRON_SECRET" http://127.0.0.1:3000/api/cron/daily'
levelrail-cli apps scheduled-tasks run my-site <task-id>
```

Replace `3000` with the port the app listens on, and `/api/cron/daily` with your route. Check the task with `apps scheduled-tasks list my-site` after the first run.

### Plan for these

| Vercel feature | Status on Levelrail |
| --- | --- |
| Edge Functions and Edge Middleware runtime | None. Everything runs as a normal Node container. Middleware that only uses Node-compatible APIs works. Code that depends on the edge runtime needs to move to the Node runtime. |
| Image Optimization CDN | No global image CDN. `next/image` runs inside your container, so it uses your server's CPU and memory and is served from wherever your node is. Consider `sharp` in the image, or `images.unoptimized`. |
| Global CDN and edge caching | None built in. Caddy serves from the node or nodes you run. ISR and the Next.js data cache live on the container's filesystem, so use a volume if they must survive redeploys. Multiple replicas do not share that cache. |
| Web Analytics and Speed Insights (real-user Core Web Vitals) | No browser-side analytics. Server-side request metrics exist (rate, 4xx and 5xx, p50, p95, p99 per app). The [integrations](/integrations) page lists third-party options such as PostHog. |
| Blob, KV, Edge Config | No drop-in equivalents. Managed Redis exists, but you rewrite the client code. |
| Serverless scale to zero and autoscaling | Scale to zero exists per app as [Sleep when idle](/sleep-when-idle): an app with no requests stops and the next request starts it, with a cold start of a few seconds. There is no autoscaling, and replicas stay fixed. |
| Vercel Cron calling HTTP routes | Scheduled tasks exec a command in the container instead. |
| Build-time env for Railpack | Public-prefix app env is passed to the build (`NEXT_PUBLIC_*`, `VITE_*` and similar). See the build-time section above. |

## Render

| Render | Levelrail | Notes |
| --- | --- | --- |
| Web service from a git repository | App built from git | The importer records the repository, branch and root directory. Check the build type after import |
| Web service from an image | App from an image | The image path is carried over |
| Docker runtime | Dockerfile build | The Dockerfile path becomes the build path |
| Static site | App with a `static` build | Build command and publish directory are reported, set them after import. See [Static pages](/pages) |
| Private service | App with no public domain | Reported in the plan, keep it off the public routes |
| Background worker | App with no public route | Reported in the plan, set the same start command |
| Cron job | A scheduled job on an app | Reported as a warning, not created |
| Render Postgres | Managed Postgres | Created empty. Data is copied separately |
| Render Key Value | Managed Redis | Created empty. Pick the Redis version and size |
| Persistent disk | Volume | Mount path and size are carried over, the data is not. See [data and disks](#data-and-disks) |
| Environment variables | App env and secrets | Names and plain values are read. Secret-looking keys become secrets |
| Environment Groups | [Shared env](/environment-and-secrets) | Not read by the importer, recreate them by hand |
| Custom domains | App domains | `onrender.com` subdomains are skipped |
| Health check path | Readiness path | Carried over |
| Instance count | Replicas | Carried over |
| Plan (CPU and memory) | Memory and CPU size | Reported, pick a matching size after import |
| Pre-deploy command | `hooks.preDeploy` in the app spec | Not read by the importer. See the [app spec reference](/app-spec-reference) |
| Auto-deploy on push | Git webhook on the app | Reported, connect the repository webhook after import |
| Preview environments | [Preview environments](/preview-environments) | Enabled per app, set up by hand |
| Autoscaling | [Autoscaling](/autoscaling) (beta) | Not read by the importer. Set a policy by hand |
| Blueprint (`render.yaml`) | App spec or a stack | `import render render.yaml` emits Apps, databases and cron jobs. Static sites and environment groups are listed in the notes |

A Render cron job becomes a [scheduled job](/scheduled-jobs) on an app that holds the same code. Environment Groups map to [shared env](/environment-and-secrets) and are recreated by hand.

## Netlify

### Build from git

1. Connect the git provider in the dashboard, then check it with `levelrail-cli git-providers`.
2. Create the app from the Git repository card in the **New** wizard, or from a spec file:

   ```yaml
   version: 1
   services:
     web:
       build:
         type: static
         baseDirectory: apps/web
         command: npm run build
         publish: dist
       domains: [www.example.com]
   ```

   ```bash
   levelrail-cli apps create --name my-site --file app.yaml --service web \
     --repo https://github.com/you/site.git --ref main
   ```

3. To change the build later, use the app's **Source** tab, or:

   ```bash
   levelrail-cli apps git-source set my-site --build-type static --build-command "pnpm build" --publish-dir build
   levelrail-cli apps git-source set my-site --build-type static --infer-build
   ```

   `--infer-build` detects the framework and fills whichever of the command and publish directory you leave out.

The build runs in a toolchain container picked from your command: Hugo, Jekyll, MkDocs and Zola have their own images, everything else runs in a Node image that installs dependencies with the package manager that matches your lockfile. For another generator, set `APP_STATIC_BUILD_IMAGE` to an image that has the tool and a shell, or build elsewhere and serve the committed output. The output is capped at `APP_STATIC_BUILD_MAX_MB` (default 2048). See [Static pages](/pages).

### netlify.toml mapping

Only the keys below map. Everything else in `netlify.toml` is ignored.

| netlify.toml | Levelrail | Notes |
| --- | --- | --- |
| `build.command` | `build.command` | Static services only |
| `build.publish` | `build.publish` | Relative to the base directory |
| `build.base` | `build.baseDirectory` | The project root inside the repo |
| `build.environment` | `build.args` | Build time variables for a static build. They end up in public output, so no secrets |
| `[context.deploy-preview]` | `contexts: deploy-preview` | Env, `build.command`, `build.publish`, `build.args` |
| `[context.branch-deploy]` | `contexts: branch-deploy` | Same fields |
| `[context.branch-name]` | `contexts: "branch:<pattern>"` | An exact name or a glob such as `release/*` |
| `[context.production]` | The app's own settings | Production takes no overrides |
| `[[redirects]]` | `routes:` in `app.yaml`, or `_redirects` | `from`, `to`, `status`, `force`, `query`. Conditions are not supported |
| `[[headers]]` | `headers:` in `app.yaml`, or `_headers` | `path`, `values`, `remove` |
| `[[redirects]]` with a proxy `200` to another site | Not supported | Use a path forwarder, see below |
| `build.ignore` | Not supported | Git source path filters are a different mechanism |
| `[functions]`, `[[edge_functions]]` | Not supported | Run them as [function apps](/functions) |
| `[[plugins]]` (build plugins) | Not supported | |
| `[dev]` | Not supported | |
| `[build.processing]` (asset optimization) | Not supported | |

### Redirects and headers

Copy `_redirects` and `_headers` into the published directory unchanged. They are compiled at deploy time and removed from the served files. Single page app fallback, clean URLs, trailing slash and the 404 page are set under `static:` in `app.yaml`:

```yaml
static:
  spa: true
  cleanUrls: true
  trailingSlash: remove
  notFound: 404.html
```

Check the files before you deploy, and test a URL against the live rules:

```bash
levelrail-cli static-sites routes lint my-site --redirects ./public/_redirects --headers ./public/_headers
levelrail-cli static-sites routes test my-site /old --request-query "ref=x"
```

Differences to expect:

- A rule that is not forced is skipped when a file exists at that path. Add `!` (or `force: true`) where you relied on a redirect winning over a file.
- `Country=`, `Language=`, `Role=` and `Cookie=` conditions are skipped and reported. These need an edge runtime.
- A `200` rewrite must point at a path on the same site. Proxying to another origin is not available in static routing. A [path forwarder](/domain-traffic-controls#path-forwarders) on the domain can send a path to an external URL or another app.
- Limits apply: 1000 rules, 100 header blocks and 256 KiB per file by default. See [Static routing](/static-routing).

### Environment variables and deploy contexts

Static build env goes in `build.args`. For different values on previews and branches, set a context:

```bash
levelrail-cli apps contexts set my-site --context deploy-preview --env API_URL=https://staging.example.com
levelrail-cli apps contexts set my-site --context "branch:release/*" --build-command "npm run build:rc" --publish dist
levelrail-cli apps contexts show my-site --context branch-deploy --branch release/1.2
```

Context env is stored as plain values. Put secrets in branch env overrides (`apps branch-env set ... --secret`) or app secrets. Production deploys use the app's own settings only. See [Deploy contexts](/deploy-contexts).

### Branch deploys

Off by default. Turn them on for the branches you want:

```bash
levelrail-cli apps branch-deploys set my-site --mode patterns --branch staging --branch "feature/*"
```

Each branch gets a stable URL and rebuilds on every push. Removal happens when the branch is deleted or after `APP_BRANCH_DEPLOY_TTL` (default 336h). At most 10 live branch deploys per app by default.

### Deploy previews

Pull request previews are a separate feature, enabled per app with `levelrail-cli apps previews enable my-site`. They need a pull request and a primary domain on the control plane. See [Preview environments](/preview-environments). The docs do not say whether pull request previews cover static sites specifically, so try one on a test pull request before relying on it. Branch deploys are documented for static sites.

### Forms

Netlify finds forms in your HTML. Levelrail does not. Create each form and paste its snippet:

```bash
levelrail-cli forms create my-site contact --redirect-url https://example.com/thanks
levelrail-cli forms snippet my-site contact
```

The endpoint takes URL encoded, multipart and JSON posts. The `bot-field` input is the default spam trap, so a honeypot named `bot-field` can stay. Submissions have an inbox, search, CSV export and notifications to your existing alert channels. File uploads are not stored, there is no CAPTCHA check, and no confirmation goes back to the visitor. Forms are beta. Export old submissions from Netlify yourself, since there is no importer. See [Forms](/forms).

### Build hooks

```bash
levelrail-cli apps build-hooks create my-site --name "cms publish" --branch main
```

The URL is shown once. Point your CMS webhook at it. A POST answers `202` and builds the latest commit on the branch. Triggers are limited to 6 per hook per minute by default. See [Build hooks](/build-hooks).

### Scheduled functions

A Netlify scheduled function runs on a clock. Here the clock calls a path on a container app, and wakes it if it is asleep. A static site has no server to call, so move the handler to a [Functions](/functions) app or another container app, then:

```bash
levelrail-cli jobs create web digest --mode http --http-path /cron/digest --schedule "@hourly" --retries 3
```

Add `--background` for work that outlives a request. Http jobs cannot be declared in `app.yaml` yet, and the call carries no custom headers. See [Scheduled functions](/scheduled-functions).

### Lock deploys

Netlify's lock publishing maps to the publish lock. Builds still run, then wait as held builds until you publish them. Manual deploys and rollbacks still go live, as do safety rollbacks. Use the lock control on the app page, `levelrail-cli apps lock <app>` and `levelrail-cli apps unlock <app>`, or `PUT` and `DELETE` on `/api/v1/apps/{name}/publish-lock`. Publish a held build with `levelrail-cli apps publish <app> <deploy-id>`. See [Publish lock](/publish-lock).

### Split testing

Split testing works for static sites and container apps that have an explicit domain. On a static site you split production against retained deploys, and a variant can be promoted live. See [Split testing](/split-testing).

### Drop deploy

For a site you build by hand, with no git:

```bash
levelrail-cli deploy ./site --static
levelrail-cli deploy site.zip
```

No build runs. What you drop is what is served. See [Drop deploy](/drop-deploy).

## Cloud Run

| Cloud Run | Levelrail equivalent | Notes |
| --- | --- | --- |
| Service | An app with one service | See [Deploying apps](/deploying-apps). |
| Container image from a registry | `apps create --image`, or `image:` in `app.yaml` | Private registries use a registry credential, see below. |
| Revision | A deploy | Each deploy is recorded with its image, status and reason. `apps deploys list <app>` shows them. |
| Traffic to a previous revision, or revert | `apps deploys rollback-to <app> <deploy-id>`, or `apps rollback <app> --image <tag>` | Prior images are pinned so garbage collection cannot remove a rollback target. |
| Gradual traffic split between revisions | Canary deploys, see [Canary deploys](/canary-deploys) | Check that page for the exact split behavior before relying on it. |
| Min instances | `replicas` | Fixed, always running. `apps scale <app> --replicas N`. |
| Max instances and autoscaling | [Autoscaling](/autoscaling) | Not read from the service YAML. Set a replica count or a policy. |
| Concurrency per instance | No setting | The container serves as many concurrent requests as it can handle. Replicas share load through the ingress, see [Load balancing](/load-balancing). |
| CPU and memory limits | `resources.cpu` and `resources.memory` in `app.yaml` | `512Mi` and `1` style values. Cloud Run's CPU throttling when idle has no equivalent: the container always has its CPU. |
| Env vars | Plain env, `apps env import --file` | Applied at container create. |
| Secret Manager secrets | `apps secrets set`, envelope-encrypted and write-only | Values are never returned after save. See [Environment and secrets](/environment-and-secrets). |
| Startup probe | `health.readiness` | A deploy that fails readiness does not take traffic. |
| Liveness probe | `health.liveness` | |
| Custom domain with a managed certificate | `domains:` in the spec, or `apps domains add`, with Caddy handling TLS | See [Domains and ingress](/domains-and-ingress). |
| Cloud SQL | A managed database on Levelrail | You dump and restore the data yourself. |
| Cloud Scheduler to an HTTP endpoint | Scheduled tasks: `apps scheduled-tasks create` | A command inside the container, not an HTTP call. |
| Cloud Logging | `apps logs`, a node-local log store with search | See [Observability](/observability). |
| Cloud Monitoring request metrics | `apps requests` and `apps metrics` | Server-side request rate, errors and latency percentiles per app. |
| IAM invoker and "allow unauthenticated" | Public by default once a domain is attached. Per-domain basic auth and an auth gate exist | See [Domains and ingress](/domains-and-ingress). |
| Min instances at zero (scale to zero) | Opt-in whole-app sleep: `apps sleep enable <app> --after 30m` | Not the same thing, see [Sleep when idle](/sleep-when-idle). |

### Private image in Artifact Registry

Create a registry credential first. Artifact Registry accepts a service account key as the password with the username `_json_key`, and the host is `REGION-docker.pkg.dev`:

```bash
levelrail-cli registry-credentials create \
  --name gar-private \
  --registry-host us-central1-docker.pkg.dev \
  --username _json_key \
  --password "$(cat sa-key.json)"
```

Create a service account that has only the `Artifact Registry Reader` role for this, and keep the key out of your shell history. Check the credential before the first deploy:

```bash
levelrail-cli registry-credentials test <id>
```

Then reference it from an `app.yaml` and create the app from the file:

```yaml
version: 1
services:
  web:
    build:
      type: image
      image: us-central1-docker.pkg.dev/PROJECT/REPO/web:1.4.2
      registryCredential: gar-private
    port: 8080
    replicas: 1
    resources:
      memory: 512Mi
      cpu: 1
    health:
      readiness: { path: /healthz, interval: 5s, timeout: 2s }
    env:
      PORT: "8080"
      DATABASE_URL: { secret: true, required: true }
```

```bash
levelrail-cli apps create --file app.yaml --secret DATABASE_URL=postgres://...
```

A `{ secret: true, required: true }` variable must be supplied with `--secret` at creation, otherwise the CLI refuses to create the app. The field reference is in [app.yaml reference](/app-spec-reference), and the registry credential steps are in [Backup targets, registry credentials and app volume backups](/storage-and-volumes#registry-credentials).
