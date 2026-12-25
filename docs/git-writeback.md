---
title: "Git write-back"
tag: "Beta"
description: Read files from a connected repository and commit changes to a branch or pull request under a bot identity, with a secret scan and an audit entry on every write.
---

Levelrail can write to a repository you connected on GitHub, GitLab, Gitea, Forgejo, Bitbucket Cloud or Azure DevOps. A change always lands on a branch, and you can open a pull request from it in the same call. It never pushes to the default branch.

## What you need

For GitHub:

- The GitHub App is connected and installed on the account that owns the repository.
- The App has contents and pull request write access. Apps registered before this feature only asked for read access: GitHub shows an update request on the App, accept it. Until then a write answers 409 with that message.

### Deploy key instead of the App

With no GitHub App access, or while the App still lacks write access, Levelrail falls back to the SSH deploy key of an app whose source is the same repository (an `ssh` repo URL with a deploy key and a pinned host key, see the git source settings). The deploy key needs write access on the repository. The same bot identity, secret scan, limits and audit entry apply. A deploy key can push a branch but cannot open a pull request: the response carries `pr_note` and the audit entry says `via: deploy_key`. Open the pull request on the git host.

### GitLab, Gitea, Forgejo, Bitbucket Cloud and Azure DevOps

Connect the account under Settings, Git connections, with a token or OAuth grant that may write (GitLab: the `api` scope and at least Developer on the project; Gitea and Forgejo: repository write; Bitbucket Cloud: repository and pull request write; Azure DevOps: the **Code (Read & write)** scope). Name the host on each call: `?provider=gitlab`, `gitea`, `forgejo`, `bitbucket` or `azure_devops`, plus `&connection=<id>` to use an account other than the default. Without `provider` the call means GitHub. These calls never fall back to a deploy key.

- A GitLab pull request is a merge request. Projects in subgroups work: the owner part is the whole group path.
- GitLab records the bot as the commit author, and the connected account as the committer.
- Gitea must be 1.20 or newer.
- On Bitbucket Cloud the bot is the commit author. A symbolic link or submodule is never overwritten.
- On Azure DevOps the owner part is the project, as in `Shop/app`, and the account decides the organization. Descriptions are cut at 4000 characters, the most it accepts.
- On Bitbucket Cloud and Azure DevOps a `ref` is a branch, a tag or a full commit id. The token goes only to the connected host, and a redirect is refused.
- The export to git stays GitHub only. The [failed build fix](/deploy-failures#fix-a-build-with-a-pull-request) works on all of these hosts.

## Identity

Commits are authored and committed by a bot identity, not by whoever called the API. Two settings control it, both live:

| Setting | Default |
| --- | --- |
| `git.author_name` | `levelrail-bot` |
| `git.author_email` | `levelrail-bot@users.noreply.github.com` |
| `git.author_overrides` | none. One entry per repository: `owner/repo=Name <email>` |

Set the identity under Settings, GitHub App, "Bot identity for git commits": a name and an email for every repository, plus an optional identity per repository. The same values are available as runtime settings, so the CLI and API can change them too. The `author` call and the repository page both show the identity a commit to that repository would use, so you can check an override before anyone commits.

An override entry is `owner/repo=Name <email>`, and the match ignores case. A repository without an entry uses the default pair. An entry that does not parse is skipped, so the default applies. Use a noreply address so no mailbox is exposed.

Other limits: `git.writeback_max_files` (20), `git.writeback_max_file_bytes` (512 KiB) and `git.writeback_branch_prefix` (`levelrail/`). Branches you name must start with the prefix.

## CLI

```sh
levelrail-cli git file get acme/web docs/setup.md
levelrail-cli git file put acme/web docs/setup.md --from ./setup.md --message "docs: update setup" --pr
levelrail-cli git commit acme/web --message "chore: bump config" --change app/config.yml=./config.yml --delete old.yml --pr
levelrail-cli git pr open acme/web --head levelrail/20261212-101500 --title "Update setup docs"
```

For another host add `--provider`, and `--connection <id>` for a non default account:

```sh
levelrail-cli git file get acme/platform/web docs/setup.md --provider gitlab
levelrail-cli git file get Shop/app docs/setup.md --provider azure_devops
levelrail-cli git commit acme/web --provider forgejo --message "chore: bump config" --change app/config.yml=./config.yml --pr
```

Every command accepts `--json`.

## API

| Call | Purpose |
| --- | --- |
| `GET /api/v1/git/repos/{owner}/{repo}/file?path=&ref=` | read one file |
| `GET /api/v1/git/repos/{owner}/{repo}/tree?path=&ref=` | list a directory |
| `GET /api/v1/git/repos/{owner}/{repo}/author` | the bot identity and limits a commit here would use |
| `POST /api/v1/git/repos/{owner}/{repo}/commits` | commit changes to a branch, optional `open_pr` |
| `POST /api/v1/git/repos/{owner}/{repo}/pulls` | open a pull request from a branch |

Reads need the sensitive read ability, writes the sensitive write ability.

## Export an app

An app can be written to the repository as `levelrail.yaml`, see [Export an app to git](/iac/git-export).

## Dashboard

The repository page shows the file tree, opens a file in an editor, and commits the change to a branch with an optional pull request. It shows the bot author before you commit. If the GitHub App has no write access yet, the page says so and links to the App settings on GitHub, and a deploy key can stand in.

## MCP tools

These write to GitHub only.

| Tool | Purpose |
| --- | --- |
| `git_file_get` | read one file at a ref |
| `git_file_put` | commit one file to a branch, optional pull request |
| `git_pr_open` | open a pull request from an existing branch |

The write tools only exist when the server runs with writes allowed, and an agent token is held for approval when its operator controls say so.

## What gets refused

A refused commit answers 422 with a list of `refusals`, each with a stable `code`, and nothing is written.

| Code | Meaning |
| --- | --- |
| `default_branch` | the branch is the default or a protected name |
| `bad_branch` | the branch does not start with the configured prefix |
| `bad_path` | absolute path, `..`, or a path inside `.git` |
| `duplicate_path` | the same path twice in one commit |
| `file_too_large`, `too_many_files` | over the configured limits |
| `binary_content` | the file is not text |
| `no_message`, `no_changes` | missing message or empty change list |
| `secret_found` | a file looks like it holds a credential |

For `secret_found` the response lists `findings` with the rule, path, line and a fingerprint. The value itself is never returned or logged. Move the credential into a secret reference and try again.

## Agents and approval

A call made with an agent token is held for a person when that agent's operator controls are set to hold. The request waits in the approvals list like any other held agent action and runs once, as sent, after approval. The commit still goes through the secret scan, the limits and the bot identity when it runs, and the audit entry names the agent. Human sessions and plain tokens are not held.

## Audit and tokens

Every commit, refusal and pull request writes an audit entry with the actor, the agent name when there is one, the repository, branch, commit and file paths. File contents are never recorded. The GitHub token is minted per call, limited to that one repository, kept in memory and never returned.

## Not covered yet

Bitbucket Server (Data Center) repositories, signed commits, and opening a pull request through a deploy key.
