---
title: "Pipelines quickstart"
sidebarTitle: "Pipelines quickstart"
description: "Pick a starter template, lint it on your laptop, keep it at project level, apply it to an app and watch the run."
"og:url": "https://docs.levelrail.com/pipelines-quickstart"
---

This page takes a pipeline from a starter file to a watched run. The full file format is in [Pipelines](/pipelines).

## Where jobs run today

A run executes on the control plane host or on a node of your own that the job is placed on (see node labels in [Pipelines](/pipelines)). There are no hosted or remote builder machines: nothing runs anywhere you have not added. Anything that runs a container needs Docker on that node.

## 1. Pick a template

```sh
levelrail-cli pipelines templates
levelrail-cli pipelines templates go-ci --out ci.yaml
```

| Template | What it does |
| --- | --- |
| `go-ci` | `go vet` and `go test`. |
| `node-ci` | Install, lint, test and build for Node. |
| `docker-deploy` | Build the app image from its Dockerfile and deploy it. |
| `node-deploy` | Test, build, then deploy on success. |
| `build-then-promote` | Deploy to a staging app, wait for approval, then promote. |
| `nightly-job` | A scheduled job for checks and backups. |

`levelrail-cli pipelines templates` lists every template. In the dashboard, open an app's pipelines and choose **Use a template**.

## 2. Lint it

```sh
levelrail-cli pipelines lint ci.yaml
```

`lint` is `validate`: it checks the file locally with the same rules the server applies on save, prints each problem with its line, severity and rule id, and exits non-zero when there is an error. Warnings (`image-unpinned` for an image with no tag or `latest`, `literal-secret` for a credential-looking variable set to a literal value, `deploy-without-environment` for a job that deploys without naming an environment) are printed but do not change the exit code. The editor shows the same problems as you type, and a graph of the jobs and what each one needs sits under the YAML. The graph is read only; the YAML is the source.

## 3. Keep it at project level

A pipeline does not have to belong to one app. Save it on the project, then apply it to any app in that project:

```sh
levelrail-cli pipelines save --project my-project ci.yaml
levelrail-cli pipelines project list my-project
levelrail-cli pipelines project apply my-project ci web
```

A project pipeline is a stored definition. Applying copies it onto the app with the same checks as a normal save, and runs belong to that app. The apply refuses an app outside the project. API: `GET`, `PUT`, `DELETE /api/v1/projects/{id}/pipelines/{name}` and `POST .../{name}/apply` with `{"app": "web"}`.

## 4. Run and watch

```sh
levelrail-cli pipelines run web ci --ref refs/heads/main --watch
```

`--watch` prints a line each time the run, a job or a step changes status, and exits non-zero when the run fails or is cancelled. `--interval` sets how often it reads the run. Use `--follow` instead to stream the log output.

## Not covered yet

GitHub Actions, Gitea, Forgejo, Woodpecker, Drone, GitLab CI and Jenkins files convert with [pipelines import](/pipelines-import). Editing stages and dependencies in the graph is also not available.
