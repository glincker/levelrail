---
title: "CLI guide for coding agents"
sidebarTitle: "Agent CLI guide"
description: "How a coding agent with a shell uses levelrail-cli: a limited token, command search, JSON output, what needs a person, and when MCP fits better."
"og:url": "https://docs.levelrail.com/coding-agents-cli"
---

Give your agent this page. If it can run shell commands, start with the CLI. No tool list is loaded up front: the agent looks up the commands it needs, when it needs them.

## Get limited access

Never give an agent a `root` token. Start read only and add abilities when a task needs them.

The agent can ask for its own token. It prints a link and a code, and a person approves it in the dashboard and picks the abilities:

```sh
levelrail-cli agents login --name coding-agent --client claude-code --ability read
```

The token is saved under the profile `agent-coding-agent`. Use it with `--profile agent-coding-agent` or `APP_PROFILE=agent-coding-agent`.

Or a person creates a token and puts it in `APP_API_TOKEN`, with the server address in `APP_API_URL`:

```sh
levelrail-cli tokens create --name coding-agent --preset observer --agent "Claude Code"
```

`observer` is read only. `deployer` adds deploys and rollbacks. Never write a token into a file in the repository or into a chat.

## Check the sign-in

```sh
levelrail-cli whoami --json
```

Exit code 0 means the saved login works. Otherwise the output names the command a person must run. An agent must not approve its own sign-in.

## Find a command

```sh
levelrail-cli help diagnose      # best three matches
levelrail-cli apps diagnose -h   # flags of one command
levelrail-cli help topics        # commands by area
```

Search with one or two words. `levelrail-cli commands --json` lists every command, but it is very large, so do not load it into an agent's context.

To install the built-in agent skills:

```sh
levelrail-cli agents skills install claude-code
```

## Read the output

Add `--json` to parse results. A failure then prints an error object with `code`, `why` and `next`. Read them before retrying. `levelrail-cli help exit-codes` lists the exit codes.

## Deploy and check

```sh
levelrail-cli apps deploy <app> --image <image> --diff   # preview only
levelrail-cli apps deploy <app> --image <image>
levelrail-cli apps deploys wait <app>
levelrail-cli apps diagnose <app>
levelrail-cli apps logs <app> --since 1h
levelrail-cli apps rollback <app>
```

Deploys and rollbacks need the `deploy` ability. A read only token is refused. Report that instead of working around it.

## Ask a person first

Ask before anything that deletes, restores or overwrites data, before a deploy into a protected environment (`--confirm` or `--yes`), and whenever a command is held for approval.

## When MCP fits

Use [MCP](/coding-agents) when the client has no shell, such as a chat app, or when you want typed tools and a server mode that hides changing tools (`--mode read-only`). Keep the default tool set small. Listing every tool with `--all` costs far more context.
