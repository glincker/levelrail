---
title: "Export an app to git"
tag: "Beta"
description: Write one app as a levelrail.yaml file to a branch of a connected repository as the bot identity, with a read-only comparison against the file already there.
---

Levelrail can export a running app as declarative documents and commit them to your repository, so the repository holds a record of how the app is set up. The commit uses the same write path as [git write-back](/docs/git-writeback): bot author, branch prefix, secret scan, audit entry, and an optional pull request.

## What is written

The export is the same output as `levelrail export --app <name>`. Environment values are written as `${{ env.NAME }}` placeholders and secrets as references, so no value reaches the repository. Settings the documents cannot express are listed in the pull request description.

## Compare first

Before writing, Levelrail reads the existing file on the base branch and plans it against live state without applying anything. The `drift` field of the answer is one of:

| State | Meaning |
| --- | --- |
| `missing` | the file does not exist yet |
| `same` | the file already matches live state |
| `differs` | the file would change something, `changes` lists what |
| `unreadable` | the file could not be parsed or planned, `issues` says why |

When the exported text is identical to the file, nothing is committed and `changed` is false.

## CLI

```sh
levelrail git export web --repo acme/infra --drift-only
levelrail git export web --repo acme/infra --path apps/web.yaml --pr
```

## API

`POST /api/v1/apps/{name}/iac/export` with `repo` (owner/name), and optionally `path` (default `levelrail.yaml`), `base`, `branch`, `drift_only`, `open_pr`, `pr_title`. It needs the sensitive write ability. An agent token is held for approval when its operator controls say so.

## MCP

The `git_export_app` tool does the same and is only present when writes are allowed.

## Not covered yet

Exporting a whole project at once, applying a merged pull request back to the server, and Gitea or GitLab repositories.
