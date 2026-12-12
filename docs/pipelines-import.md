---
title: "Pipelines: import from other CI"
sidebarTitle: "Import from other CI"
description: "Convert GitHub Actions, Gitea, Forgejo, Woodpecker, Drone, GitLab CI and declarative Jenkins files into pipeline files, with a report that accounts for every construct."
"og:url": "https://docs.levelrail.com/pipelines-import"
---

`pipelines import` reads CI files on your machine and writes [pipeline](/pipelines) files plus a report. It never contacts a server and never runs anything from the input.

```sh
levelrail-cli pipelines import github . --out ./.pipelines
levelrail-cli pipelines import jenkins ./Jenkinsfile --strict
```

Pass one file or a directory. For `github`, a repository root reads `.github/workflows`. For `jenkins`, a directory reads `Jenkinsfile` and `*.jenkinsfile`. Without `--out` the pipelines go to stdout and the report to stderr.

| Flag | Meaning |
| --- | --- |
| `--out DIR` | Write the pipeline files, `import-report.md` and `import-report.json`. |
| `--strict` | Exit non-zero when anything is unsupported. |
| `--image IMAGE` | Job image used for hosted runners and `agent any`. Default `ubuntu:24.04`. |
| `--force` | Replace existing files in `--out`. |
| `--json` | Print the report as JSON. |

## Read the report

Every construct gets a row with its file and line:

- `mapped`: converted.
- `partial`: converted, with a difference described in the note.
- `unsupported`: not converted.

An unsupported step becomes a step that fails, so a converted pipeline cannot pass while skipping work. An unsupported condition becomes `if: "false"`. A trigger with a filter that has no equivalent is left off, so the pipeline never starts more often than before.

Secrets are referenced by name only. The report lists the secrets to create on the app. A variable with a credential-like name and a hardcoded value becomes a secret reference. Values written directly inside scripts are copied as part of the script, so review the output before you commit it.

## GitHub Actions

| Source | Result |
| --- | --- |
| `push`, `pull_request`, tags, `schedule`, `workflow_dispatch`, `merge_group` | `on` |
| `jobs`, `needs`, `env`, `timeout-minutes`, `continue-on-error`, `container` | same fields |
| `strategy.matrix` with literal lists | `matrix` |
| `strategy.fail-fast`, `max-parallel` | `fail_fast`, `max_parallel` (fail-fast skips instances not yet started, it does not cancel running ones) |
| `services` with `image`, `env`, `--health-cmd` | `services` (ports are not published, reach a service by its name) |
| `if` using comparisons and status functions | `if` |
| `concurrency` | `concurrency` |
| `environment` | an approval step |
| `actions/checkout` | built in checkout |
| `actions/cache` | cache on the next run step |
| `actions/upload-artifact`, `download-artifact` | artifact steps |

| `runs-on: ubuntu-22.04` | job `image: ubuntu:22.04` (`ubuntu-latest` uses `--image`) |
| `runs-on: [self-hosted, linux, gpu]` | `runs_on: [gpu]`, the labels a build node must carry (`self-hosted` and `linux` are dropped) |

Other actions, reusable workflows, other service options, permissions and Windows or macOS runners are unsupported. YAML aliases are rejected. A job with `services` keeps no `runs_on` labels, because services run on the control plane's own node. The report says so.

Every `uses:` step gets its own report row. Actions are never downloaded or run, so an unmapped one becomes a step that fails until you replace it with commands.

```yaml
# github-example
name: ci
on:
  push:
    branches: [main]
jobs:
  lint:
    runs-on: ubuntu-22.04
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: 20
      - run: npm ci && npm run lint
  test:
    runs-on: [self-hosted, linux, gpu]
    needs: lint
    strategy:
      matrix:
        shard: [1, 2]
    steps:
      - uses: actions/checkout@v4
      - run: npm test -- --shard=${{ matrix.shard }}
        env:
          LOG_LEVEL: debug
```

Importing it maps `lint` and `test` with `needs`, the matrix and the step `env`. The report lists `actions/checkout` as mapped, `actions/setup-node@v4` as unsupported, and each `runs-on` as partial.

## Gitea and Forgejo

`gitea` and `forgejo` read the same workflow syntax as GitHub Actions and follow the same table. A repository root reads `.gitea/workflows` or `.forgejo/workflows`, and falls back to `.github/workflows`, which both also run.

```sh
levelrail-cli pipelines import forgejo . --out ./.pipelines
```

Actions are resolved on the forge, so `uses` steps stay unsupported just as for GitHub.

## GitLab CI

`gitlab` reads `.gitlab-ci.yml`. Jobs keep their stage, `needs`, `image`, `services`, `variables`, `before_script`, `script` and `allow_failure`. `after_script` becomes a `finally` step and `artifacts.paths` become job artifacts.

```sh
levelrail-cli pipelines import gitlab .gitlab-ci.yml
```

| Source | Result |
| --- | --- |
| `stages`, job `stage` | `stages` and job `stage` |
| `rules` with `if` on `$CI_COMMIT_BRANCH`, `$CI_COMMIT_TAG` or `$CI_PIPELINE_SOURCE` and `when: never` | job `if`, first match wins |
| `when: always`, `on_failure`, `never` | `always()`, `failure()`, `false` |
| `variables` with literal values | `env`, credential-looking names become secret references |

The workflow starts on every push, tag and merge request, so narrow it with the job rules. `include`, `workflow`, `extends`, `only` and `except`, `parallel`, `environment`, `trigger`, `retry`, `timeout`, `when: manual` and `delayed`, rules with `changes` or other conditions, and variables that refer to other variables are not converted: the job is disabled or the step fails, and the report says why. `cache`, `tags` and `interruptible` are dropped. Because `needs` keeps stage order, a job never starts earlier than in GitLab.

## Lint rows

Each converted file is also linted. A finding appears in the report as a row named `lint <path>` with the rule id in the note: a warning shows as partial, an error as unsupported, so a file that converted but still needs attention is visible in one place.

## Woodpecker and Drone

`woodpecker` reads `.woodpecker/*.yaml` or `.woodpecker.yaml`. `drone` reads `.drone.yml`. Both formats run each step in its own image, so consecutive steps with the same image become one job (they share a workspace) and a change of image starts a new job that waits for the previous one.

```sh
levelrail-cli pipelines import woodpecker . --out ./.pipelines
levelrail-cli pipelines import drone .drone.yml
```

| Source | Result |
| --- | --- |
| `commands`, `image`, `failure: ignore` | step script (with `set -e`), job image, `continue_on_error` |
| `environment`, `from_secret`, `secrets` | `env`, secret references |
| `when` or `trigger` with `event`, `branch` include list | `on` triggers |
| step `when` with `event`, `branch`, `ref`, `status` | step `if` |
| `services` with image and environment | job `services` |
| Woodpecker `matrix` with literal lists | `matrix`, `${NAME}` becomes the matrix value |
| `clone` disable, `skip_clone` | no checkout |

Plugin steps (`settings`), `detach`, `privileged`, volumes, `depends_on` between steps (steps run in file order), `branch.exclude`, multi document Drone files and YAML anchors are not converted. A trigger filter that cannot be kept leaves the trigger off. `CI_*` and `DRONE_*` variables are not set, the report says where a script reads one.

## Jenkins

Only declarative pipelines are converted. A scripted pipeline is reported as unsupported as a whole.

| Source | Result |
| --- | --- |
| consecutive `stage` blocks with the same image | steps of one job, so they share a workspace |
| `parallel` | separate jobs |
| `sh`, `echo`, `checkout scm`, `timeout`, `retry`, `dir`, `withEnv` | steps |
| `environment`, `credentials()` | `env`, secret references |
| `when` with `branch`, `buildingTag`, `changeRequest`, `not`, `allOf`, `anyOf` | `if` |
| `input` | an approval step |
| `post` | one job per condition, after all stages |
| `parameters`, `cron` without `H` | `parameters`, `on.schedule` |

`script` blocks, shared libraries, `tools` and plugin steps are unsupported.

## Limits

Inputs are capped. Override with `APP_CI_IMPORT_MAX_BYTES` (512 KiB per file), `APP_CI_IMPORT_MAX_DEPTH` (40), `APP_CI_IMPORT_MAX_NODES` (20000) and `APP_CI_IMPORT_MAX_FILES` (100).
