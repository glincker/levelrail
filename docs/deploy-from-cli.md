---
title: "Deploy from your computer"
sidebarTitle: "Deploy from CLI"
description: "Deploy the current directory to your Levelrail server with one command, no git remote and no registry needed, then roll back or follow the logs."
"og:url": "https://docs.levelrail.com/deploy-from-cli"
---

After this guide one command deploys the current directory to your Levelrail server, builds it there, and prints the app URL once it is healthy.

## What does the deploy command do? {#what-this-does}

`levelrail-cli deploy` packs a directory on your machine, uploads it to the control plane, builds it there and follows the deploy until the app is healthy. You need no git remote, no registry and no SSH access. It is the quickest way to try an app that is not in a repository yet.

The directory needs a `Dockerfile` or a stack Levelrail detects (Node, Go, Python, Java and others, built with Railpack). For a Docker Compose project, `levelrail-cli up` deploys the folder (when it has no root Dockerfile or app spec), the same as [`levelrail-cli compose deploy <app> --dir .`](/compose-apps#deploy-a-compose-project-from-a-local-folder). For a static site, see [Drop deploy](/drop-deploy): `levelrail-cli deploy ./site --static` or a `.zip`.

## How do I deploy a directory? {#deploy-a-directory}

<Steps>
<Step title="Sign in once">
<Tabs>
<Tab title="Device code">
```bash
levelrail-cli login --device
```
</Tab>
<Tab title="API token">
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...
```
</Tab>
</Tabs>
</Step>
<Step title="Deploy from the project folder">
```bash
levelrail-cli deploy
```
</Step>
<Step title="Verify the app is up">
The command prints the app URL on stdout when the deploy is healthy. Open it, or check it from a shell:

```bash
curl -I https://demo-app.203-0-113-10.sslip.io
```
</Step>
</Steps>

The first run creates an app named after the directory, with the port taken from the Dockerfile `EXPOSE` line or the detected framework. Running it again uploads the new contents and deploys them to the same app. Pass a path to deploy another folder, `--app NAME` to pick the app name, and `--port N` to override the port.

To try the folder on its own URL without changing the app, add `--preview`. See [Preview a folder from your computer](/preview-environments#preview-a-folder).

Before anything is sent you see what will be uploaded:

```text
deploy: /home/you/demo-app as app "demo-app" (Dockerfile)
  4 files, 107 B to upload (.gitignore, node_modules, .git and .env files are skipped)
  largest files:
          83 B  Dockerfile
          15 B  src/server.js
           6 B  .gitignore
           3 B  package.json
Proceed? [Y/n]
```

After you confirm, the CLI uploads the archive, streams the build log, waits for the deploy and prints the app URL on stdout:

```text
created app "demo-app" on port 3000
  uploading 100% (208 B of 208 B)
  uploaded 208 B as 3f9c1a0b52de
building "demo-app" (deploy dep_1)
step 1/2 FROM node:22-alpine
...
deploy dep_1: healthy
https://demo-app.203-0-113-10.sslip.io
```

On the first deploy of a new domain the certificate is requested only when the app goes live, so the URL can refuse connections for up to a minute. When the certificate is not issued yet, the summary adds `live on <url> (certificate is being issued, usually under a minute)` on stderr, and `--json` carries `"certificate": "pending"`. Pass `--wait-url` to block until it is issued (limit `APP_DEPLOY_CERT_WAIT`, default 2m).

An upload is a one-off build: pushing to the repository afterwards does not deploy it. When the directory is a git checkout whose `origin` remote is a repository URL and the app has no git source yet, a healthy deploy (here and in `up`) ends with one line on stderr naming the exact `apps git-source set APP --repo URL --branch BRANCH` command to connect it. Nothing is connected for you. Set `APP_GIT_SOURCE_HINT=off` to hide the line.

The exit code is 0 for a healthy deploy, 7 when the deploy failed or rolled back and a timeout code when `--timeout` (default 15 minutes) ends before the deploy finishes. The deploy itself keeps running after a timeout.

## Can I start with a Dockerfile? {#starter-dockerfile}

`levelrail-cli apps dockerfile` writes a starter Dockerfile (Node.js, Go, Python or plain static files) from what is detected in the directory, plus a `.dockerignore` if there is none. It works offline and never changes an existing file. Use `--print` to see it first. Check the start command and port before you deploy.

## What is uploaded? {#what-is-uploaded}

Everything in the directory except:

- files matched by `.gitignore` (the root one and nested ones),
- `.git`, `node_modules`, `.next`, `.nuxt`, `.turbo`, `.venv`, `venv`, `__pycache__`, `target`, `coverage`, `.terraform` and `.DS_Store`,
- secret-looking files: `.env`, `.env.*` (except `.env.example`, `.env.sample` and `.env.template`), `*.pem`, `*.key`, `id_rsa*` and `id_ed25519*`.

A `.gitignore` rule that starts with `!` cannot bring a secret file back. Symbolic links and special files are never uploaded. To send an ignored path on purpose, name it with `--include`, for example `--include .env`. Editor and agent config (`.claude`, `.cursor`, `.idea`, `.windsurf`, `.codex`, `.fleet`, `.history`, `.aider*`, `.vscode/settings.json`, `*.local.json`, `*.local.yaml`, `settings.local.*`) is also skipped by default, and `--include` sends any of it.

`--dry-run` lists the files that would be uploaded and changes nothing:

```bash
levelrail-cli deploy --dry-run
```

## How do I set environment variables and build arguments? {#environment-and-build-arguments}

```bash
levelrail-cli deploy --env LOG_LEVEL=info --build-env NODE_ENV=production
```

`--env` sets runtime variables on the app and is repeatable. `--build-env` passes Dockerfile `ARG` values to the build and is repeatable. It is refused up front, before anything is created or uploaded, for a build that has no Dockerfile; those builds read `--env` at build time (for example `NEXT_PUBLIC_*` values are inlined). For secrets use `--secret KEY=VALUE` or `levelrail-cli apps secrets set`, not `--env`, because env values are visible in the app's env list. A value typed on the command line can stay in your shell history, so prefer the prompt or a file.

To set many at once, pass a file:

```bash
levelrail-cli deploy --env-file .env
```

Names that look sensitive are stored as secrets and the rest as plain variables. A name the app already has keeps its kind. `--env` and `--secret` win over the file, empty entries are skipped, and only names are printed. The file itself is left out of the upload unless `--include` names it.

### Variables the app needs {#variables-the-app-needs}

Before anything is uploaded, `deploy` and `up` read `.env.example` (also `.env.sample`, `.env.template`, `env.example` and `.env.dist`). A name with a blank or placeholder value counts as needed, and `up` adds the secrets your `app.yaml` marks as required. Names the app already has, or gets from a connection, its environment, project or organization, are left out.

For a new app:

- On a terminal, if the folder's `.env` has values for some of them, you are first asked once, by name, whether to send those. Only the needed names are sent, and the default is no.
- On a terminal you are asked for each one still missing. Input is hidden for names that look secret, and those are stored as secrets. Press Enter to leave one unset.
- Without a terminal, or with `--yes` or `--json`, the command stops before it changes anything and lists every missing name with the flag that sets it. `.env` is not read; pass `--env-file .env` to send it.

For an app that already exists, missing names from the example file only print a warning on stderr and the deploy goes on, so a CI job keeps working when `.env.example` gains a name. A required secret from `app.yaml` that has no value is still asked for, or stops the command.

Pass `--allow-missing-env` to deploy without them.

## What are the size limits and how long are uploads kept? {#size-limits-and-retention}

| Setting | Default | Where |
| --- | --- | --- |
| `APP_UPLOAD_MAX_BYTES` | 512 MiB (compressed) | CLI, and seeds the live `deploy.upload_max_bytes` runtime setting on the control plane |
| `APP_UPLOAD_MAX_FILES` | 50000 files | control plane |
| `APP_UPLOAD_MAX_EXTRACTED_BYTES` | 2 GiB after extraction | control plane |
| `APP_UPLOAD_RETENTION` | 168h | control plane |

When the directory is over the cap the CLI stops before uploading and says which variable to raise. Excluding build output in `.gitignore` is usually the better fix.

The control plane keeps each uploaded archive under its data directory for the retention period, then deletes it. Uploading identical content again reuses the stored archive. Deploy history shows each upload as "Uploaded" with the archive hash and file count, and no git commit.

## How do I roll back or redeploy an earlier upload? {#roll-back-or-redeploy-an-earlier-upload}

Every build is tagged with its archive hash, so the normal rollback works:

```bash
levelrail-cli rollback demo-app
```

To rebuild an earlier upload from the stored archive without sending the directory again, pass its digest, or a unique prefix of at least 8 characters (the full digest is printed after every upload):

```bash
levelrail-cli deploy --app demo-app --upload-hash 3f9c1a0b
```

This only works while the archive is still within the retention period; after that, deploy the directory again.

## What checks run on an upload? {#security}

- The upload endpoint needs the `deploy` ability on the token or session, and every upload is written to the audit log. Archive contents are never logged.
- Archives are checked before they are stored and again when extracted: absolute paths, `..` segments, symbolic links, hard links, devices and other special files are rejected, and file count and expanded size are capped so a small archive cannot expand into a disk-filling bomb.
- Stored archives live in the control plane data directory, never in a web-served path.

## How do I retry safely in CI? {#safe-retries-in-ci}

`apps deploy`, `apps rollback` and `apps promote` send an `Idempotency-Key` header in CI, so a re-run of the same CI job is applied once and the first result is replayed. The key is derived from the app, the image (or target environment) and the run id: `GITHUB_RUN_ID` plus `GITHUB_RUN_ATTEMPT`, else `CI_PIPELINE_ID` plus `CI_JOB_ID` (CircleCI and Buildkite also add their job id), else `BUILD_TAG`. Outside CI no key is sent, so repeating a command always runs it again. Pass `--idempotency-key` to set your own.

The CLI retries HTTP 429 and 503 only for idempotent requests or requests carrying an `Idempotency-Key`, waiting for `Retry-After` (seconds or HTTP date) plus a little jitter. Two environment variables bound it:

- `LEVELRAIL_RETRY_MAX`: retries after the first attempt (default `3`, `0` turns retry off).
- `LEVELRAIL_RETRY_MAX_WAIT`: total time spent waiting, in seconds or a duration such as `90s` (default `60s`).

Responses also carry `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` (seconds until the budget is full again).

## What if the deploy does not go as planned? {#troubleshooting}

<AccordionGroup>
<Accordion title="The URL refuses connections right after the first deploy">
On the first deploy of a new domain the certificate is requested only when the app goes live, so the URL can refuse connections for up to a minute. Pass `--wait-url` to block until it is issued.
</Accordion>
<Accordion title="The CLI stops before uploading and names a variable">
The directory is over the size cap. Raise the variable it names, or exclude build output in `.gitignore`, which is usually the better fix.
</Accordion>
<Accordion title="A .env or key file is missing from the app">
Secret-looking files are never uploaded. Send one on purpose with `--include`, for example `--include .env`, or set secrets with `levelrail-cli apps secrets set`.
</Accordion>
<Accordion title="The command exits with code 7">
The deploy failed or rolled back. Read the streamed build log, fix the cause and deploy again. A timeout ends the wait, not the deploy.
</Accordion>
<Accordion title="--build-env is refused">
The build has no Dockerfile. Those builds read `--env` at build time instead.
</Accordion>
</AccordionGroup>

## Related

- [Use any CI](/use-any-ci) has GitLab CI, CircleCI, Jenkins and Buildkite templates that build elsewhere and deploy with `apps deploy --image`.
- [Deploying apps](/deploying-apps) covers git sources, images, rollbacks and promotion.
- [Getting started](/getting-started) installs the control plane and the CLI.
