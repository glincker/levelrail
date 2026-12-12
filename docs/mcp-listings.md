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
| `--mode` | `agent-core` | `agent-core`, `read-only`, `standard` or `full`, see [MCP tools](/mcp). |
| `--transport` | `both` | `stdio`, `http` or `both`. |
| `--api-url` | `APP_API_URL`, then a placeholder | Base URL for the remote snippet. |
| `--json` | off | `{client, mode, api_url, snippets: [{transport, file, language, content}]}`. |

It writes nothing and never prints a token: the stdio snippet forwards `APP_API_TOKEN` by reference and the remote snippet sends `Authorization: Bearer` with the same variable. Use `levelrail-cli mcp add <client>` to write the file for you. The dashboard shows the same snippets under Integrations, in the "Add to your coding agent" card.

## Tool counts

| Mode | Tools at session start | All tools |
| --- | --- | --- |
| `agent-core` | 15 | 15 |
| `read-only` | 15 | 220 |
| `standard` | 19 | 256 |
| `full` | 21 | 272 |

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
