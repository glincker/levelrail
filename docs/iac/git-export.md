---
title: "Export an app to git"
tag: "Beta"
description: Write one app as a levelrail.yaml file to a branch of a connected repository as the bot identity, with a read-only comparison against the file already there.
---

Levelrail can export a running app as declarative documents and commit them to your repository, so the repository holds a record of how the app is set up. The commit uses the same write path as [git write-back](/git-writeback): bot author, branch prefix, secret scan, audit entry, and an optional pull request.

## What is written

The export is the same output as `levelrail-cli export --app <name>`. Environment values are written as `${{ env.NAME }}` placeholders and secrets as references, so no value reaches the repository. Settings the documents cannot express are listed in the pull request description.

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
levelrail-cli git export web --repo acme/infra --drift-only
levelrail-cli git export web --repo acme/infra --path apps/web.yaml --pr
```

## API

`POST /api/v1/apps/{name}/iac/export` with `repo` (owner/name), and optionally `path` (default `levelrail.yaml`), `base`, `branch`, `drift_only`, `open_pr`, `pr_title`. It needs the sensitive write ability. An agent token is held for approval when its operator controls say so. A held export waits in the approvals list and nothing reaches the repository until a person approves it. A real export writes one `git.commit` audit entry with the repository, branch, commit, path and pull request number, and never the file content.

## MCP

The `git_export_app` tool does the same and is only present when writes are allowed.

## Drift alerts

After a real export (a commit was made), the server remembers the repository, path and base branch for that app. Set the runtime setting `iac.drift_check_interval_seconds` (60 to 86400, default 0 which is off) and it compares each exported app's repository file with live state on that interval. The check is read only and uses its own short lived read token.

- When the file and live state differ, or the file is gone, an `iac.drift_detected` event is queued and a failing commit status `levelrail/iac-drift/<app>` is posted on the base branch head.
- When they match again, `iac.drift_cleared` is queued and the status turns successful.
- Events are sent only when the verdict changes. The status is re-posted when the base branch head moves while the verdict stands.
- Status text and event payloads carry the app, repository, path and change counts, never file content or live values.
- Commit statuses need a GitHub App connection. Over a deploy key the events still fire and no status is posted.

## Not covered yet

Exporting a whole project at once, applying a merged pull request back to the server, and Gitea or GitLab repositories.
