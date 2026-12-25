---
title: "Git sync for stacks"
tag: "Experimental"
description: Keep a stack in step with a git branch. Set the sync, rotate a webhook secret, add the GitHub or GitLab webhook, and choose what a push may change.
"og:url": "https://docs.levelrail.com/iac/git-sync"
---

A stack can read its documents from a git branch. Levelrail fetches the branch, plans it against what runs now, and applies only when you turn that on. A push webhook makes this happen within seconds of a commit instead of on the next poll.

## 1. Create the stack and set the sync

Create the stack as usual, then point it at a repository:

```bash
lrail stack sync set infra \
  --repo https://github.com/acme/infra.git \
  --branch main \
  --path stacks/infra \
  --credential-ref app:web \
  --interval 300 \
  --enable
```

Apply, prune and deploy stay off unless you pass `--apply`, `--prune` and `--deploy`. `stack sync set` merges with the current settings: flags you leave out keep their value, `--clear-credential` drops the credential, and a new sync needs `--repo`, `--branch` and `--path`. The command refuses `--prune` or `--deploy` without `--apply`, and it prints a reminder for every one that is off. Check the result any time:

```bash
lrail stack sync status infra
lrail stack sync refresh infra   # fetch and plan once now
```

Every command takes `--json`. The REST calls behind them are `GET` and `PUT /api/v1/stacks/{name}/sync`, where `apply`, `prune` and `deploy` must each be sent as true or false.

| Field | Meaning |
| --- | --- |
| `--branch` | The only branch that triggers a sync. Pushes to any other branch are ignored. |
| `--path` | Folder inside the repository that holds the stack documents. It must stay inside the checkout. |
| `--credential-ref` | A connected app (`app:<name>`) whose git credential reads a private repository. Never a token value. |
| `--webhook-only` | `true` stops the interval poll for this stack: only the webhook and a manual refresh trigger it. |
| `--apply` | Off: a sync only plans and reports pending changes. On: a sync hands a pending plan to the normal apply path, so `require_approval` still asks a human. |
| `--prune` | Needs `--apply`. Lets the apply remove resources that left the documents. |
| `--deploy` | Needs `--apply`. Lets the apply roll out apps whose spec changed. A webhook never deploys on its own: this flag decides. |

## 2. Rotate the webhook secret

```bash
lrail stack sync webhook-secret rotate infra
```

The command prints the `secret`, and the absolute `sync_url` and `refresh_url` built from the dashboard URL setting (the request's own host when none is set), (with `--json` as an object with those three keys) and warns on stderr that the secret is not shown again. It is stored sealed and no GET returns it; `lrail stack sync status infra` only says whether one is set. Rotating again replaces it. Deleting the stack removes it; turning the sync off keeps it, and deliveries signed with the old one stop working. Root or a stack admin can rotate, and each rotation is in the audit log.

## 3. Add the webhook

Two URLs exist per stack:

| URL | What a push does |
| --- | --- |
| `https://cp.example.com/api/v1/hooks/stacks/infra/sync` | Plans, and applies when the stack sets `apply`. |
| `https://cp.example.com/api/v1/hooks/stacks/infra/refresh` | Plans only, whatever `apply` says. |

**GitHub**: repository Settings, Webhooks, Add webhook. Payload URL is one of the URLs above, content type `application/json`, secret is the rotated secret, events: just the push event. GitHub signs each delivery with `X-Hub-Signature-256`; a delivery signed only with the older SHA-1 header is refused.

**GitLab**: project Settings, Webhooks. URL is one of the URLs above, secret token is the rotated secret, trigger: push events. GitLab sends the token in `X-Gitlab-Token`.

## What the webhook answers

| Answer | When |
| --- | --- |
| `202` with `status: queued` | A push to the configured branch started a sync. |
| `202` with `status: coalesced` | A sync is already running; this push folded into one pending run. |
| `202` with `ignored: branch`, `tag`, `deleted`, `ping` or `event` | The delivery was signed but is not a push to the configured branch. |
| `404` | Unknown stack, sync turned off, no secret yet, or a wrong signature. All look the same on purpose. |
| `413` | The body is larger than `stacks.sync_webhook_max_body_kb` (64 KB by default). Raise it in runtime settings for very large pushes. |
| `415` | The content type is not `application/json`. |
| `429` | The per address or per stack webhook rate limit was hit. |

The webhook answers at once and never waits for the fetch. Only the ref and the head commit are read from the payload. Repeated deliveries are harmless: a stack never runs two syncs at once, and a burst becomes at most one running and one pending sync. Each trigger emits a `stacks.sync_triggered` event with the verb, branch, short commit and provider, never the payload.

## Commit status on the repository

After each sync of a commit, Levelrail posts one commit status named `levelrail/stack-sync/<stack>` to the git host of the repository (the connected GitHub App, or the `credential-ref` app's connection, which GitLab, Gitea, Bitbucket and Azure DevOps need):

| State | When |
| --- | --- |
| `failure` | The sync failed. The description holds the error code only, never file content. |
| `pending` | The plan has changes that are not applied yet, or an approval is outstanding. The description lists the create, update and delete counts. |
| `success` | The plan is empty, or the commit was applied. |

A status is posted again only when the commit or the state changes, so a poll that finds nothing new posts nothing. A failed post is logged and never changes the sync. Turn it off with the runtime setting `stacks.sync_report_status` (default on).

## Plans on pull requests

When the stack sync webhook also receives GitHub `pull_request` events, Levelrail plans the stack at the pull request head and reports it back. A pull request into the synced branch that touches the synced path gets one `levelrail/plan` check run and one comment that is edited on every push and marked closed when the pull request closes. Both list create, update and delete counts and resource names only, never values. A pull request never applies anything, and pull requests from forks and drafts are skipped.

| Runtime setting | Default | Meaning |
| --- | --- | --- |
| `stacks.sync_pr_plan` | `true` | Turns pull request plans on or off. |
| `stacks.sync_pr_plan_max_rows` | `25` | Resources listed in the comment, the counts always cover all. |
| `stacks.sync_pr_plan_timeout_seconds` | `120` | Time one plan may take. |

Add the `Pull requests` event to the webhook you already created for the stack. The delivery is verified with the same secret as a push.

## Safety checks on every sync

- A document that holds a plaintext secret is refused with `sync_secret_in_repo`. Reference secrets instead of writing them into git.
- A fetch is refused with `sync_disk_low` while free disk is below `stacks.sync_min_free_mb`.
- Repository size, file count and file size are capped by the `stacks.sync_*` runtime settings.

See the [error codes](/iac/errors) for every code a sync can report, and `lrail stack sync status <stack>` for the latest commit, plan hash and counts.
