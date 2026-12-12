---
title: "Pipelines: import from other CI"
sidebarTitle: "Import from other CI"
description: "Convert GitHub Actions, Gitea, Forgejo, Woodpecker, Drone and declarative Jenkins files into pipeline files, with a report that accounts for every construct."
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

Other actions, reusable workflows, other service options, permissions and Windows or macOS runners are unsupported. YAML aliases are rejected.

## Gitea and Forgejo

`gitea` and `forgejo` read the same workflow syntax as GitHub Actions and follow the same table. A repository root reads `.gitea/workflows` or `.forgejo/workflows`, and falls back to `.github/workflows`, which both also run.

```sh
levelrail-cli pipelines import forgejo . --out ./.pipelines
```

Actions are resolved on the forge, so `uses` steps stay unsupported just as for GitHub.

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
