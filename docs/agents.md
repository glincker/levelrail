---
title: Working with AI agents
description: Connect an AI coding agent to your instance, scope its token, and give it the instructions it needs to deploy safely.
"og:url": "https://docs.levelrail.com/agents"
---

An agent talks to the platform the way you do: through the CLI (`levelrail-cli`) or the MCP server (`levelrail-mcp`). Everything it does goes through the normal API with the token you give it, so its access is exactly that token's abilities, and every change lands in the audit log under the agent's name.

## Set up a project with `init`

Run this in the project root:

```bash
levelrail-cli init
```

It detects the stack and writes three files:

| File | What it is |
| --- | --- |
| `app.yaml` | The app spec, validated with the same parser the control plane uses before it is written. |
| `AGENTS.md` | Instructions for an agent: deploy, wait, read a failure, roll back, set env and secrets safely. Uses the CLI name you ran and your API URL when the CLI knows it. |
| `.mcp.json` | A stdio MCP server entry. The token is an env var reference (`${APP_API_TOKEN}`), never a value. |

Detection order: Dockerfile, compose file, `package.json` (Next.js, NestJS, Express, Fastify, Vite), `go.mod`, Java (`pom.xml`, Gradle), Python (`requirements.txt`, `pyproject.toml`, `Pipfile`), then a plain `index.html` static site. Provider names match the build system's own, so what `init` reports lines up with what a deploy will detect. Nothing from the project is executed.

Flags:

- `--dry-run` shows the plan and changes nothing.
- `--force` overwrites files that already exist. Without it existing files are skipped, and the diff of what would change is shown.
- `--yes` skips the confirmation prompt. A script without a terminal must pass `--yes` or `--dry-run`.
- `--json` prints the plan and result as one JSON value.
- `--mode` picks the tool exposure written to `.mcp.json`: `agent-core` (default), `read-only`, `standard` or `full`.
- `--dir`, `--api-url`, `--profile` and `--mcp-binary` override the directory, the URL written into the files, the credentials profile and the MCP binary name.

## Install the skill

The repository ships an agent skill that covers the deploy, wait, diagnose and roll back loop, so an agent follows the safe path without you pasting in instructions:

```bash
levelrail-cli agents skills install claude-code   # offline, from the skills built into the CLI
npx skills add https://github.com/glincker/levelrail --skill levelrail
```

`agents skills install` writes into the client's skills folder (`--global` for your home directory, `--dir` for anywhere else) and never overwrites a file you changed unless you pass `--force`.

`agents doctor [client]` checks in one go that you are signed in, that the MCP entry is present and answers, that installed skill files match this CLI and which tool profile the entry uses. Each failed line names the next command. It never writes anything.

## Verify the connection

```bash
levelrail-cli mcp verify          # every configured client
levelrail-cli mcp verify cursor --json
```

It reports the config entry, server binary, token, server reachability, abilities, mode and tool count, with a fix for each problem. A connected agent can then call `get_onboarding_status`, or run the `first_run` prompt.

The skill makes the agent run `levelrail-cli whoami --json` first and reuse the saved login. Only when that reports no usable credential does it hand you the exact command to run; it never signs in or approves a sign-in for itself. A repeat `auth login` on a machine that already has a working login changes nothing, and an approved device that the server issued a trusted-device cookie for is not asked for new-device approval again on that server. A repo's `.levelrail/profile` pointer never decides where a token goes on its own: its `api_url` is used only when a saved profile already uses that address, otherwise `whoami --json` reports the mismatch and the command a person runs to proceed.

Then ask your agent: "Deploy this repo to my Levelrail and tell me when it is live." The skill makes it block on `levelrail-cli apps wait <app>`, whose exit code (and `--json` outcome) says whether that exact deploy converged.

`levelrail-cli init` writes the same guidance into a project's own `AGENTS.md`, filled in with that project's app name and API URL.

## Modes

The MCP server exposes a subset of its tools depending on the mode. Each mode loads a different slice of the tool list into the client context.

| Mode | Tools | Use it for |
| --- | --- | --- |
| `agent-core` (a tool profile, `--tool-profile agent-core`) | 15 | Shipping and debugging one app. The default for `init`. |
| `read-only` | Part of the 378, in on-demand toolsets | Observers that must not change anything. |
| `standard` | Part of the 378, in on-demand toolsets | Read and mutating tools, no destructive ones. |
| `full` | 378 tools in on-demand toolsets | Every tool, including destructive ones. |

Exact per-toolset counts are in [MCP tool surface](/mcp-tool-surface); [Agent tooling audit](/agent-tooling-audit) explains how token costs are measured.

Three more tool profiles suit one kind of job. Choose one with `--tool-profile` or `APP_MCP_TOOL_PROFILE`. The mode and the token's abilities still apply.

| Profile | Use it for |
| --- | --- |
| `coding` | Build, deploy and preview one app. |
| `incident` | Find why an app is failing, then restart, resume or roll it back. |
| `review` | Read only: deploys, scans and approvals. |

## Tokens

Give each agent its own token so its actions are attributable and it can be revoked alone.

```bash
levelrail-cli tokens create --name ci-agent --preset deployer --agent "Claude Code"
```

`--preset` takes `observer`, `deployer` or `operator` (see the table below); `--abilities` sets an explicit list instead.

The `--agent` label is shown on the tokens page and recorded on every audit entry the token makes. Filter the audit log by it with `audit-log --agent NAME` or the agent chip on the audit log page. Settings > Agents in the dashboard shows the MCP connect snippet (copyable, per mode), lists agent tokens with their last used time, and has a "Create agent token" flow with the same three presets:

| Preset | Abilities | Can do |
| --- | --- | --- |
| Read-only observer | `read` | Look at apps, logs, metrics and deploys. |
| Deployer | `read`, `deploy` | Also trigger deploys and rollbacks. |
| Full operator | `read`, `read:sensitive`, `write`, `write:sensitive`, `deploy` | Also change config, env vars, domains and secrets. Never `root`. |

The token is shown once, when it is created. Store it in your shell profile or secret manager as `APP_API_TOKEN`, not in the repo.

## Read logs by level

The app Logs page (Search tab) shows a chip per level (error, warn, info, debug) with the number of loaded lines at that level, and a "Showing N of total" line. Each row has a gutter with an icon and the level word, so the level does not depend on color. The search loads the newest 1,000 matches; the total counts every match in the range. Agents get a capped excerpt of the same data from `levelrail-cli logs query` or the MCP `query_logs` tool, which filter by `level`, time window and text.

## Dry run before changing anything

- `plan_change` (MCP) previews a single mutating tool call without running it, and `plan_apply` previews a resource file. `levelrail-cli apply --dry-run` is the CLI form.
- `levelrail-cli apps preflight NAME` checks DNS, ports, disk, the image and required env before a deploy.

## Wait for a deploy

An agent should never assume a deploy worked. `wait_for_deploy` (MCP) or `levelrail-cli apps wait NAME` blocks until the deploy converges and reports success or the structured failure. On failure, read it with `levelrail-cli apps deploys show NAME DEPLOY_ID`, fix one thing, and retry. Roll back first if production is down.

## Next steps

<CardGroup cols={2}>
<Card title="AI assistant integration" href="/ai-assistant">

Run `levelrail-mcp` over stdio or HTTP and scope its token.

</Card>
<Card title="Agent tooling audit" href="/agent-tooling-audit">

Token cost per mode and the budget tests.

</Card>
</CardGroup>

## Hold over-budget actions for approval

Each agent has an `on_exceed` setting next to its daily caps: `refuse` (default, the request gets a 429) or `hold`.
Set it with `agents budget <id> --on-exceed hold` or `PUT /api/v1/agents/{id}/budget`.

The deploy cap counts every call that changes which version serves: deploys, builds, compose deploys, rollbacks, promotions,
template upgrades, static site and function releases, canary and split weight changes, and scheduling a deploy or creating an app.
A pipeline run, rerun, retry or replay counts when the pipeline has a deploy, promote or rollback step. An app update counts
only when it changes the image, and a preview or dry run does not count. One call costs one deploy, so a bulk or project
deploy costs 1 however many apps it covers.

With `hold`, a deploy or delete past the cap does not run. It creates one entry in the normal deploy approvals queue and
the call returns 202 with `approval_id` and a message. Repeating the call while it waits reuses the same approval. A person
with the deploy ability (delete also needs write) approves or rejects it in the approvals queue. After an approval the agent
retries the call once and it passes; the next retry past the cap is held again. Held, approved and denied each write an audit row.
An agent token can never approve or reject, including its own hold.

To wait for the answer, call `wait_for_deploy_approval` (MCP, `poll_again` means call again) or run `levelrail-cli deploy-approvals wait ID`, which exits 0 when approved, 5 when rejected or expired and 6 at `--timeout`.

## Task pass

For one job, give an agent hours and a list of apps instead of days and the whole instance:

```sh
levelrail-cli agents create --name fix-web --client claude-code --ability deploy --hours 3 --app web
```

The agent expires after those hours. Each listed app must exist. The agent can change only those apps, and only to deploy, roll back, restart, stop, start, edit env and secrets, edit app settings and health, or manage previews. Every other change is refused, including new database links, clone, promote and project moves. Reads are not narrowed by the list. Every other limit still applies. A pass holds up to 20 apps (`APP_AGENT_PASS_MAX_APPS`).

## Refusals

A refused agent request carries `reason_code` and `next`, so the agent does not retry or guess. `next` is one of `wait` (the daily cap resets), `narrow_the_target` (the change is outside what this agent may touch) or `ask_a_person`.

## Proposed fix

`diagnose_app_failure` returns `proposal`: at most one change with the values that undo it, when the cause is certain and there is exactly one safe fix. Otherwise `no_safe_proposal` says why. Nothing is applied: the agent sends the change as a normal request.

## Agent timeline and undo

`agents timeline <id> [--since 24h] [--until ...] [--limit N] [--json]`, `GET /api/v1/agents/{id}/timeline` and the
`list_agent_activity` MCP tool (`agent_id`) list what one agent did. A deploy, rollback, delete or config change carries a
`risk` and, when a restore point or an earlier succeeded deploy is recorded, an `undo` call. Nothing is snapshotted for this.
Config changes show risk but have no undo.

## Agent sessions and reversal

`agents session <id> [--limit N] [--json]` lists what one agent changed, grouped into sittings, newest first, and says what reversing each change would take: `exact` (an earlier successful deploy), `restore point` (a recently deleted resource) or `none`. It runs nothing. Grouping is a guess: changes less than `APP_AGENT_SESSION_GAP` (default 30m) apart count as one sitting.

Each sitting also has an undo order: the commands to run, newest first. Several deploys of one app become one rollback to the state before the sitting, and a deleted resource is restored once. A change is left out, with the reason, when the resource was changed again afterwards (by someone else, a later sitting or a push deploy), when a later change cannot be matched to an app or database, when too much history has passed to check, or when nothing recorded can reverse it. Apps and databases you cannot read are not listed.

The API is `GET /api/v1/agents/{id}/session-plan` with the timeline's `since`, `until`, `limit` and `before` filters. A dashboard session or a token with the `root` ability can read it. `truncated: true` means older entries were not read, so raise the limit.

