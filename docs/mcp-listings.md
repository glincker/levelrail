---
title: "MCP listings and client config"
description: "What is ready to list Levelrail's MCP server in agent registries and marketplaces, what needs an owner account, and how to print a ready config for your client."
"og:url": "https://docs.levelrail.com/mcp-listings"
---

Levelrail ships a local MCP server (`levelrail-mcp`, stdio) and an experimental remote endpoint (`<control plane URL>/mcp`, streamable HTTP, behind the `mcp-http` feature). This page says which registry files are in the repository and what is still needed before each listing can go live. Nothing here is published automatically. Tool counts per mode are in [MCP tool surface](/mcp-tool-surface).

## Print a config for your client

```bash
levelrail-cli mcp print-config claude-code
levelrail-cli mcp print-config cursor --transport http --api-url https://console.example.com
levelrail-cli mcp print-config vscode --mode read-only --json
levelrail-cli mcp print-config codex
```

| Flag | Default | Effect |
| --- | --- | --- |
| client | required | `claude-code`, `cursor`, `vscode` or `codex`. |
| `--mode` | `agent-core` | `agent-core`, `read-only`, `standard`, `full`, `coding`, `incident` or `review`, see [MCP tools](/mcp). |
| `--transport` | `both` | `stdio`, `http` or `both`. |
| `--api-url` | `APP_API_URL`, then a placeholder | Base URL for the remote snippet. |
| `--json` | off | `{client, mode, api_url, snippets: [{transport, file, language, content}]}`. |

It writes nothing and never prints a token: the stdio snippet forwards `APP_API_TOKEN` by reference and the remote snippet sends `Authorization: Bearer` with the same variable. Use `levelrail-cli mcp add <client>` to write the file for you. The dashboard shows the same snippets under Integrations, in the "Add to your coding agent" card.

## Connect a desktop client

`levelrail-cli mcp install <client>` prints the remote MCP entry for `claude-desktop`, `cursor`, `vscode` or `claude-code`, and the config file it belongs in for your operating system. It makes no network calls and reads no token: the entry only names an environment variable, `LEVELRAIL_MCP_TOKEN` by default (change it with `--token-env`). The server URL is `--url`, or the server the CLI is already set up for, plus `/mcp`.

```
levelrail-cli mcp install cursor
levelrail-cli mcp install vscode --url https://console.example.com --write
levelrail-cli mcp install claude-code
```

Without `--write` it is a dry run. With `--write` it shows a diff, asks before writing (`--yes` skips the question), saves a timestamped backup of the old file, keeps every other server and key in place, and writes the new file in one step. It stops if the file is not plain JSON (comments are not supported), if an entry with the same name exists (add `--force` to replace it, or `--name` to use another name), or if the path leads outside your home folder through a link. `claude-code` has no file to edit, so it prints a `claude mcp add` command to run.

| Client | File | Token in the entry |
| --- | --- | --- |
| `cursor` | `~/.cursor/mcp.json` | `${env:NAME}` in the header, expanded by Cursor. |
| `vscode` | user `mcp.json` (`~/Library/Application Support/Code/User` on macOS, `~/.config/Code/User` on Linux, `%APPDATA%\Code\User` on Windows) | `${env:NAME}` in the header, expanded by VS Code. |
| `claude-desktop` | `claude_desktop_config.json` (`~/Library/Application Support/Claude` on macOS, `~/.config/Claude` on Linux, `%APPDATA%\Claude` on Windows) | Not expanded by the app: paste the token over the placeholder by hand. Uses the `mcp-remote` bridge through `npx`. |
| `claude-code` | none, prints a command | `${NAME}` kept as text, expanded by Claude Code. |

The Claude Desktop bridge form, the Linux Claude Desktop path and how Claude Code expands variables in a stored entry follow the vendors' public docs at the time of writing and have not been tested against every release. Check the client's own MCP page if a connection fails.

## Tool counts

| Mode | Tools at session start | All tools |
| --- | --- | --- |
| `agent-core` | 15 | 15 |
| `read-only` | 15 | 304 |
| `standard` | 19 | 385 |
| `full` | 21 | 415 |
| `coding` | 19 | 19 |
| `incident` | 21 | 21 |
| `review` | 18 | 18 |

These numbers are checked against the budget tests, so a listing never states a count the server does not have.

## Status per listing

| Listing | File in the repo | State | Needs the owner |
| --- | --- | --- | --- |
| Official MCP Registry | `server.json` (schema 2025-12-11, npm package `levelrail-mcp` and a remote entry with a host variable) | Ready, rendered per release by `scripts/render-mcp-server-json.mjs` | Publish with `mcp-publisher`. The name `io.github.glincker/levelrail` proves the GitHub org, so no domain is needed. A name under our own domain (for example `com.<domain>/levelrail`) needs a DNS TXT record or an HTTP key at `/.well-known/mcp-registry-auth`, a decision on which domain, and the rename of `name` plus its guard in the render script. |
| Smithery | `smithery.yaml` | Ready (container, stdio, read-only default) | Account and a submission from the repository. |
| Glama | `glama.json` | Ready | Claim the listing with the maintainer account. |
| Claude Code plugin marketplace | none yet | Not started | A marketplace repository (`.claude-plugin/marketplace.json` with `owner`, `plugins`) or a submission to the official directory. The plugin would carry the `.mcp.json` printed above. |
| Docker MCP catalog | none yet | Not started | A pull request to the catalog repository with a server entry. |

The remote entry in `server.json` is a template: `{levelrail_host}` is the user's own host and the bearer token is a secret input, so the registry never holds a credential. Remote MCP is experimental, so the listing says so in its description until the feature leaves beta.
