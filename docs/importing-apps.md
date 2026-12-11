---
title: "Importing apps"
description: Import an app from a repo URL, a docker run command, an image, a compose file or a Dockerfile, review the deployment plan, then deploy it.
"og:url": "https://docs.levelrail.com/importing-apps"
---

After this guide you can turn a repository URL, an image, a compose file or a docker run command into a planned Levelrail app, and deploy it when the plan looks right.

For a repository, the [New app wizard](/new-app-wizard) reads the files and pre-fills the build, port, health path, variables and databases for you.

The "New app" dialog opens with one input, "Import anything". Paste or upload what you already have and Levelrail classifies it and shows a deployment plan preview before anything is created. The same flow is available from the CLI (`levelrail-cli import`), the HTTP API (`POST /api/v1/imports/plan`) and the MCP server (`plan_import`).

A plan is a preview only. Deploying it uses the existing create, build and compose endpoints; there is no separate deploy path.

## What can I paste? {#what-you-can-paste}

| Input | Example | What the plan does |
| --- | --- | --- |
| Repo URL | `https://github.com/owner/repo`, `gitlab.com/group/sub/repo`, a Gitea or Bitbucket URL, or a plain `http(s)://` git URL with no owner path (a self-hosted git server, e.g. `https://git.example.com/myrepo.git`) | Reads a few files from the repo and picks a build method, port and health path. Deploys through the build endpoint. github.com, gitlab.com, bitbucket.org and codeberg.org still need a real owner/repo path; any other host just needs a repository path. |
| `docker run` command | `docker run -d -p 8080:80 -v data:/data nginx:1.27` | Maps the flags onto an app and lists every flag it cannot support. |
| Image reference | `ghcr.io/owner/app:1.0.0` | Deploys the image as is. Warns when the tag is `latest` or missing. |
| Compose file | pasted or uploaded `docker-compose.yml` | One plan per service, validated with the same rules as the Docker Compose deploy. |
| Dockerfile | pasted or uploaded | Extracts `EXPOSE` and `ENV`. A Dockerfile alone has no build context, so the plan cannot be deployed until it lives in a repo. |

Classification is automatic. The web UI shows a "Looks like" hint while you type, and the server's decision is final.

## How is a repository detected? {#repository-detection}

For a repo URL the plan reads a small, fixed set of files over HTTPS from the host's raw-file endpoint (GitHub, GitLab including subgroups, Bitbucket, Gitea and similar). Nothing is cloned to disk and nothing from the repo is executed. Private repos cannot be read this way; connect them through a git provider first.

Detection order:

1. A compose file (`docker-compose.yml`, `docker-compose.yaml`, `compose.yaml`, `compose.yml`) whose services are all prebuilt images is planned as a compose deploy. A compose file that builds from source falls through to the next step with a warning.
2. A root `Dockerfile` is planned as a Dockerfile build. The port comes from `EXPOSE`.
3. Manifest files (`package.json`, `go.mod`, `requirements.txt`, `pyproject.toml`, `Pipfile`, `pom.xml`, `build.gradle`, `Gemfile`, `composer.json`, `index.html`) pick a Railpack build or a static site, with framework defaults for the port and a health check path guess (Next.js, Nuxt, NestJS, Express, Django, FastAPI, Flask, Spring, Rails, Sinatra, Laravel and others).
4. If nothing matches and the repo is on a public host, Railpack's own provider detection is tried.

The plan states why it chose the build method.

Limits are set with environment variables on the control plane:

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_IMPORT_MAX_FILE_BYTES` | `524288` | Largest single file read from a repo |
| `APP_IMPORT_MAX_FILES` | `32` | Files read per plan |
| `APP_IMPORT_FETCH_TIMEOUT` | `20s` | Per-request timeout |

Outbound requests use the same SSRF guard as webhooks: loopback, private and link-local addresses are refused unless `APP_NOTIFY_ALLOW_PRIVATE_NETWORKS=true`. Only `http` and `https` repo URLs are accepted.

### Ruby and PHP

Railpack builds Ruby and PHP projects, and the import plan fills in what its start commands expect:

| Stack | Port | Health path | Env suggested |
| --- | --- | --- | --- |
| Rails (`rails` in the Gemfile) | 3000, or the port in the Procfile `web:` line or `config/puma.rb` | `/up` | `RAILS_ENV=production` (Railpack's start command passes `-e $RAILS_ENV`, so it must be set), `RAILS_SERVE_STATIC_FILES=true`, `SECRET_KEY_BASE` (required) |
| Sinatra or other Rack app | 3000 (Railpack starts `rackup` on `${PORT:-3000}`) | `/` | none |
| Laravel (`laravel/framework` or `artisan`) | 80 (FrankenPHP and Caddy) | `/` | `APP_KEY` (required) |
| Plain PHP (`composer.json`, `public/index.php`) | 80 | `/` | none |

Laravel runs `php artisan migrate --force` on every start. Set `RAILPACK_SKIP_MIGRATIONS=true` if the app has no database yet.

## What about buildpack apps? {#buildpack-apps}

An app written for a buildpack platform, with a `Procfile` and no Dockerfile, is built with Railpack. Levelrail does not run Heroku buildpacks, does not read `.buildpacks` or `project.toml`, and has no buildpack layer to select.

- **Supported:** a Dockerfile at the repository root (built with BuildKit), or a stack Railpack detects from files such as `package.json`, `go.mod`, `requirements.txt`, `Gemfile` or `composer.json`. See [Ruby and PHP](#ruby-and-php) for the defaults the plan fills in.
- **Procfile:** the import plan uses the `web:` line to guess the port. On the first git deploy of a repository with no app spec, each process type also becomes a service and `release` becomes a pre-deploy hook, see [Procfile and app.json at deploy](/app-spec-reference#procfile-and-app-json-at-deploy). To keep that layout in `app.yaml`, run `levelrail-cli import config` in the repository.
- **Dockerfile or Railpack:** if the repository has a Dockerfile it wins, and the Dockerfile's `CMD` or `ENTRYPOINT` is what runs, except where the Procfile translation above applies: there each Procfile command replaces `CMD`. If you want Railpack, remove the Dockerfile or build from a subdirectory.
- **Build log:** the first line names the builder that ran and why. A Dockerfile build says `builder: Dockerfile (Dockerfile)`, or the path relative to the build context, for example `builder: Dockerfile (deploy/Dockerfile.prod)`. A Railpack build says `builder: Railpack (no Dockerfile in the repository)`. For a Railpack build, a second line appears when `.buildpacks`, `project.toml` or a `Procfile` is present. It lists the file names found and says `.buildpacks` and `project.toml` are not run as buildpacks. The line uses file names only, never file contents. Built and unit tested. Not yet proven on a real host: no real BuildKit build has been run with this line.
- **Not supported:** custom buildpacks, buildpack-specific env such as `BUILDPACK_URL`, and languages Railpack does not detect. Add a Dockerfile for those.

## How are environment variables handled? {#environment-variables}

For repos the plan scans `.env.example`, `.env.sample`, `.env.template`, `env.example`, `.env.dist`, compose `environment:` sections and Dockerfile `ENV`. Each variable is reported as:

- **required**: the value is empty or a placeholder such as `changeme`, `your_..._here`, `<...>` or `${VAR}`. Deploy is blocked until it has a value.
- **has default**: a real-looking default exists.
- **secret**: the name contains `SECRET`, `TOKEN`, `PASSWORD`, `KEY` and similar, or the value is a URL with credentials.

The plan never echoes a secret-looking default back. Secret values you enter are stored as encrypted secrets, not plain env vars. A `-e NAME=value` in a `docker run` command that looks secret is treated as required so you re-enter it.

## Which docker run flags are read? {#docker-run-flags}

Supported: `-p/--publish` (host and container ports, optional IP and protocol), `-e/--env`, `-v/--volume` (named volumes and bind mounts), `--restart`, `--name`, `-m/--memory`, `--cpus`, `--entrypoint`, the image and its command, and `--network` (only noted). The command is tokenized (quotes, backslash escapes, backslash-newline continuations) and never run through a shell.

Some inputs need care:

- A host bind mount (`-v /srv/data:/data`) is flagged "needs root approval", because only root may create one.
- Mounting `/var/run/docker.sock` is flagged, since it gives the container control of the host.
- `-e NAME` with no value takes its value from your shell in Docker; enter it in the plan instead.
- `--env-file` cannot be read from here; paste its variables into the env table.
- Only the first `-p` port is routed through the ingress; other published ports stay on the host.

Flags that are not supported are listed as warnings and ignored, never dropped silently:

| Flag | Note |
| --- | --- |
| `--privileged`, `--cap-add`, `--device`, `--security-opt` | privilege and device changes |
| `--pid`, `--ipc`, `--uts`, `--userns`, `--cgroupns` | shared namespaces (`--pid host` is called out explicitly) |
| `--network host` | host networking; ports are published instead |
| `--mount` | runtime tuning |
| `--link`, `--volumes-from`, `--dns-search`, `--dns-option`, `--ip`, `--mac-address`, `--network-alias` | legacy links and network detail |
| `--user`/`-u`, `--workdir`/`-w`, `--hostname`/`-h`, `--group-add`, `--stop-signal` | process settings |
| `--log-driver`, `--log-opt`, `--label`/`-l`, `--label-file`, `--annotation`, `--cidfile` | metadata and logging |
| `--gpus` | set GPUs on the app after it exists |
| `--health-cmd` and other health flags | add an HTTP health check on the app afterwards |
| `--runtime`, `--platform`, `--cpuset-cpus`, `--memory-swap`, `--cpu-shares`, `--oom-score-adj`, `--kernel-memory`, `--storage-opt` | runtime and resource tuning |

## How do I run an import? {#run-an-import}

<Tabs>
<Tab title="UI">

Open New app, paste into "Import anything" (or upload a compose file or Dockerfile), and choose Preview plan. The plan shows the source, the build method with its reason, an editable app name and container port, an env table with Required and Secret indicators and inline value inputs, volumes, a domain suggestion and warnings. Deploy stays disabled until every required variable has a value. Deploying a repo opens the live build log. The template, image, git and compose cards below the input remain available.

</Tab>
<Tab title="CLI">

```bash
# preview only, creates nothing
levelrail-cli import https://github.com/owner/repo
levelrail-cli import ghcr.io/owner/app:1.0.0
levelrail-cli import -f docker-compose.yml
levelrail-cli import --docker-run "docker run -d -p 5432:5432 -e POSTGRES_PASSWORD=x postgres:16"

# create and deploy; required variables come from --env, or are prompted for on a terminal
levelrail-cli import https://github.com/owner/repo --deploy --name site --env API_TOKEN=abc

# machine readable plan
levelrail-cli import nginx:1.27 --json
```

When required variables have no value and no terminal is attached, `--deploy` fails and lists them. Other flags: `--port`, `--ref`.

</Tab>
<Tab title="API">

`POST /api/v1/imports/plan` needs the write ability and returns the plan JSON. The body is `{"text": "...", "kind": "repo|docker_run|image|compose|dockerfile", "ref": "", "name": "", "port": 0, "env": {}}`; only `text` is required. Supplying `env` values satisfies required variables and injects them into a generated compose file. The `plan_import` MCP tool wraps the same call, is read-only, and its result carries repository text that should be treated as untrusted data.

</Tab>
</Tabs>

## What does the import report show? {#import-report}

A compose or docker run import returns a report before anything is deployed. Each row names the field (`kind`, `path`), a plain `reason`, a `severity` and a `fix` hint. `levelrail-cli import` prints it, and `--json` includes it as `report`.

- `blocker`: the plan cannot deploy as written, for example `privileged`, `pid: host`, `network_mode: host` or a protected host bind mount without a grant.
- `changes-behavior`: the field is dropped or changed and the service may run differently, for example `cap_add`, `cpuset`, a `CMD-SHELL` healthcheck in an image without a shell, or a host bind mount.
- `ignored-safe`: informational, for example `container_name`, `tty`, a pinned `platform`, an `x-levelrail-node` pin or a port without a host port.

The report only describes the plan. It never changes what gets deployed.

## What if the plan looks wrong? {#troubleshooting}

### Plan shows the wrong build method or is missing settings

**Likely cause:** The detection algorithm looked at the wrong files, or the repository structure does not match a known provider pattern.

**How to confirm:** Check the plan's "detected as" reason. Look at the files listed in the plan and verify they match what you expected.

**Fix:** If the detection is wrong, you can override the build method before deploying. For a git repo, switch to the dashboard or CLI and use `--build-type dockerfile`, `--build-type railpack`, or `--build-type static` to override the auto-detected method.

### Unsupported providers

**Symptom:** the build fails with `detected provider "deno", only node, golang, java, python, ruby, and php are supported`.

**Cause:** Railpack recognises more stacks than Levelrail has verified. Only the listed providers are accepted; others fail early instead of building something untested.

**Fix:** add a `Dockerfile` to the repository and use `--build-type dockerfile`.

### Repository could not be read

**Likely cause:** The repository is private and the control plane has no credentials for it. Or the repository URL is invalid, or the host is unreachable.

**How to confirm:** The plan will fail with a message about the repository being unreachable or private.

**Fix:** For private repositories, connect the git provider in Settings > Git integrations first, then paste the repository URL again. The control plane will read the repo through the authenticated provider. For public repositories, verify the URL and git host are correct and reachable.

### Missing or invalid required environment variables

**Likely cause:** A required setting was not filled in, or the value is invalid.

**How to confirm:** The plan shows which variables are required (marked with an indicator) and which have no value.

**Fix:** Fill in all required variables before deploying. Secret variables will be stored encrypted. Non-secret values are stored as config.

### Docker run command is not parsed correctly

**Likely cause:** The command has unsupported flags, or the syntax is incorrect.

**How to confirm:** The plan shows warnings for unsupported flags and lists which ones were ignored.

**Fix:** Remove unsupported flags from the command (they are listed in the plan). You can add them manually after the app is created in the dashboard or via the API.

### Still stuck

For help with imports, check what was detected and why in the plan preview. If the detection is consistently wrong, you can also start from a known build type (git, image, or compose) instead of importing.
