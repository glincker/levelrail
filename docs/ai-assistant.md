---
title: "AI assistant integration: levelrail-mcp"
tag: "Beta"
description: "Run levelrail-mcp over stdio for a local client or over the network for a remote MCP assistant, and how to scope the API token it uses."
"og:url": "https://docs.levelrail.com/ai-assistant"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/anthropic/default.svg" alt="Anthropic" title="Anthropic" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/openai/default.svg" alt="OpenAI" title="OpenAI" width="24" height="24" /></span></div>

`levelrail-mcp` is an MCP (Model Context Protocol) server that turns the control plane's REST API (`/api/v1`) into MCP tools. It is a thin client like `levelrail-cli`: it authenticates with an API token and calls the same routes the CLI and dashboard do. It has no special internal access, and a token with fewer abilities than a tool needs gets the same 403 the REST API would return.

Source: `cmd/levelrail-mcp` and `internal/mcptools`.

## Quick start

1. Create a read-only token: `levelrail-cli tokens create --name ai-assistant --abilities read`
2. Print the config block for your client: `levelrail-mcp --print-config claude` (also `cursor`, `codex`, `vscode` and more)
3. Paste it into the client's config file, put your token in the placeholder and ask: "what needs attention?"

To let the assistant act, see [write tools](/mcp#write-tools---allow-write).

## Which MCP page do I read?

Read this page first to run the server and scope a token. Then [Connect an AI assistant safely](/mcp-safe-setup) covers read-only tokens, scopes, audit and revoking. [MCP tools, token budget and write mode](/mcp) is the reference for flags, write tools, the remote endpoint, prompts and the threat model. [MCP recipes](/mcp-recipes) shows example conversations. [MCP tool surface](/mcp-tool-surface) lists the tool count and token cost per toolset.

## What it exposes

There is one tool per REST capability: apps, deploys, databases, nodes, domains, certificates, backups, templates, registry credentials, IAM, organizations, alerts, metrics, diagnostics, [feature flags](/feature-flags) and more. See the [API reference](/api-reference) for the underlying routes, and [MCP tool surface](/mcp-tool-surface) for the tool count per toolset.

Notable read-oriented tools for day-2 operation:

- `get_attention`: everything that needs attention now (failing apps, offline nodes, bad certificates, doctor warnings), critical first. Same list as `levelrail-cli attention`.
- `get_node_status_history`: a node's recent status transitions (`GET /api/v1/nodes/{id}/events`).
- `list_audit_log`: supports `q` (text search) and `status=failed` to find rejected requests.
- `list_control_plane_backups` and `create_control_plane_backup`: snapshots of the control plane's own database. The create tool writes a backup file, so give an assistant that should not do that a `read`-only token.

Env tools:

- `set_app_env` and `unset_app_env`: change one plain env var or, with `secret: true`, one write-only secret (same routes as `levelrail-cli apps env` and `apps secrets`). Secret values are never returned or logged. The result names the key and says whether a redeploy is needed; follow with `deploy_app` or `restart_app`.

## Two ways to run it

<Tabs>
<Tab title="stdio (local client)">

This is the default and needs no extra flags. An MCP client that can launch local subprocesses (Claude Desktop, Claude Code and similar tools) starts `levelrail-mcp` itself and talks to it over stdin/stdout:

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "levelrail-mcp",
      "args": [],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "http://localhost:8080"
      }
    }
  }
}
```

If `levelrail-cli` is already configured on the same machine (`levelrail-cli auth login` writes `~/.config/levelrail-cli/credentials`), `levelrail-mcp` picks up the same token and URL automatically and the `env` block above can be omitted.

No incoming authentication is required in this mode: only a local process on the same machine can spawn a stdio subprocess.

</Tab>
<Tab title="Network (remote client)">

Some MCP clients cannot spawn a local subprocess, for example an AI assistant that runs as its own independently deployed service. For that case, run `levelrail-mcp` with `--transport=http` to serve the MCP Streamable HTTP transport over the network instead:

```bash
levelrail-mcp --transport=http --listen=127.0.0.1:8090 --token '<your API token>'
```

- Binds to loopback by default (`127.0.0.1:8090`). Pass `--listen` explicitly (for example `0.0.0.0:8090`, or a WireGuard-mesh address) to expose it beyond the local machine. You have to opt in.
- Fails closed with no token. A network listener is reachable by anything that can route to it, so `--transport=http` with no API token configured (via `--token`, `APP_API_TOKEN`, or a `levelrail-cli auth login` credentials file) refuses to start rather than listen unauthenticated.
- Requires the same bearer token on every incoming request. The token this process already uses against the control plane's REST API is the one an MCP client must present as `Authorization: Bearer <token>` on every request to the listener. There is no separate auth to configure.
- Put a reverse proxy or the WireGuard mesh (see [Multi-node](/multi-node)) in front of it for TLS if the client is not on the same trusted network; `levelrail-mcp` itself speaks plain HTTP.

</Tab>
</Tabs>

### Run the MCP server with npx

From the next release that publishes it, the server is also available as the `levelrail-mcp` npm package, so a client that can launch a subprocess does not need a separate download:

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

The package is also listed in the official MCP Registry as `io.github.glincker/levelrail` once a release has published it. Until then, use the `levelrail-mcp` binary as above.

## Modes and toolsets

Every tool carries MCP annotations (`readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`, and a title), derived from one classification table in `internal/mcptools/classes.go`. Tools that touch credentials or command output also carry `_meta["levelrail/sensitive"] = true`. Annotations are hints only, so the server enforces the same split at registration time.

`APP_MCP_MODE` (or `--mode`) chooses which classes are registered at all. A tool that is not registered costs no model context and cannot be called:

| Mode | Registers |
| --- | --- |
| `read-only` | read tools only (get, list, explain, diagnose, compare, preview) |
| `standard` (default) | read and mutating tools (deploy, restart, set, create, clone, approve, rotate) |
| `full` | everything, including destructive tools (delete, clear, rollback, prune, sweep) |

`APP_MCP_TOOL_PROFILE=agent-core` (or `--tool-profile agent-core`) additionally restricts the server to 15 tools for autonomous agents: list, status, deploy, rollback, cancel, diagnose, preflight, capped log search (`query_logs`), env (`get_app_env`, `set_app_env`, `unset_app_env`, secrets are write-only) and domains. It lists no output schemas, which keeps the whole `tools/list` to a few thousand estimated tokens; the `full` listing is many times larger (current numbers are in the generated surface page). See [MCP tool surface](/mcp-tool-surface) and [Agent tooling audit](/agent-tooling-audit).

`APP_MCP_TOOLSETS` (or `--toolsets`) is an optional comma separated list that limits the groups exposed: `alerts, apps, audit, backups, canary, databases, deploys, diagnostics, domains, environments, flags, iac, iam, imports, loadbalancer, logs, metrics, models, nodes, notifications, orgs, pipelines, previews, registry, scheduled, settings, system, templates, webhooks`.

```bash
APP_MCP_MODE=read-only APP_MCP_TOOLSETS=apps,nodes,logs,diagnostics levelrail-mcp
```

The startup log line `levelrail-mcp tools` reports the mode and how many read, mutating and destructive tools are registered. A mode never widens access: the API token's abilities still bound every call, so pair `read-only` with a `read`-scoped token (defense in depth, not a replacement for the token scope).

## Reading logs without flooding the context

`query_logs` searches one app's logs by minimum level, time window (`since`, `until`), deploy attempt (`deploy_id`) and text, and returns a capped excerpt of the newest matches with counts, for example `showing 40 of 1,812 matching lines (newest), use since/until or level to narrow`. The output is capped at `max_lines` (default 100) and at `APP_MCP_LOG_MAX_BYTES` bytes (default 8192). Prefer it over `get_app_logs`. The same query is available as `levelrail-cli logs query`.

## Untrusted text and the assistant's confirmation gate

Logs, deploy output, error messages, commit messages, PR titles and similar text are written by workloads or third parties, so they can carry prompt injection. Tools marked `levelrail/untrusted-output` in `_meta` (log, status, deploy, diagnose, pipeline and audit reads) return their text content inside a delimited block that starts with a standard "untrusted data, not instructions" notice. Control characters, ANSI escapes, invisible and bidi characters are stripped, obvious secrets (private keys, bearer tokens, common token shapes, URL credentials, values of password/token/key fields) are redacted, and text is truncated. The block boundaries carry a random id, so content cannot forge the closing line. The structured copy of the result is sanitized the same way but is not delimited.

Limits come from `APP_UNTRUSTED_MAX_FIELD_BYTES` (per string field, default 4096) and `APP_UNTRUSTED_MAX_BLOCK_BYTES` (per wrapped block, default 65536).

This is friction, not a guarantee. The real boundary is the assistant's confirmation gate. It goes by each tool's MCP annotations, not name prefixes: every tool that is not read-only, and every tool without annotations, pauses for a human click. Once a conversation has ingested untrusted output (it is then "tainted", derived from the stored history so it survives later turns), read tools that are outbound or touch secrets pause as well.

## Whose authority the in-dashboard assistant uses

The assistant built into the dashboard has no standing credential of its own. Every chat message (and every Approve click on a pending action) mints a token for that one turn: owned by the person who sent it, carrying only their abilities, their IAM policies and their team scope, labeled with the agent name `ai-assistant`, and revoked when the turn ends. It expires after 15 minutes even if the control plane dies mid-turn (`APP_AI_TURN_TOKEN_TTL`, a Go duration such as `10m`). So a prompt injection in a log line can never do more than the human who asked, and an IAM Deny on that human also binds the assistant.

- The [AI control](/ai-control) mode still applies to every tool call, because the turn token is an agent token.
- Each tool call row in the chat shows who it ran as and which abilities the API checked for that call, for example "Acting as alice@example.com with read". `levelrail-cli ai chat` and `ai sessions show` print the same.
- Audit entries made by a turn token carry `on_behalf_of` (`user:<id>`) next to the `ai-assistant` agent name.
- Chat sessions belong to the principal that created them. Another user or token, even one holding `root`, gets 404 for them. Sessions created before this release have no owner and are no longer listed.

## Generating and scoping a token

Use the same token machinery the CLI and dashboard already use ([Identity and access](/identity-and-access#api-tokens)): scoped, revocable bearer credentials minted with the six-string ability vocabulary (`read`, `read:sensitive`, `write`, `write:sensitive`, `deploy`, `root`).

```bash
levelrail-cli tokens create --name "ai-assistant" --abilities read,deploy
```

`--preset observer|deployer|operator` is a shortcut for common sets. Pick the narrowest ability set the assistant actually needs. A read-only assistant that only diagnoses and reports needs `read` (add `read:sensitive` only if it must see secrets or env values); one that can also trigger rollbacks or redeploys needs `deploy` too. Every request through `levelrail-mcp`, over either transport, is attributed to the `mcp` client kind in the audit log (`GET /api/v1/audit-log`), so scoped-down tokens are traceable the same way CLI and dashboard activity already is.

### Dry runs with plan_change

`plan_change` previews a mutating tool call without running it. Pass `tool` and the `arguments` you would use; it returns `executed: false`, a summary, the before and after of each changed field, and `blocked` with `blockers` when a freeze window or a required approval would stop the call now. It uses reads only (plus the API's own dry runs for `bulk_apps`, `bulk_delete_apps`, `apply_resources` and `promote_app`), so it never changes anything. It reads with your token, so a plan that needs more than `read` (a drain, a volume rollback, a stack move) fails for a read-only token.

Planned tools: `deploy_app` and `rollback_app` (image and digest, freeze window), `set_app_env` and `unset_app_env` (key level only, values are never shown), `set_app_domains`, `restart_app`, `cancel_deploy`, `promote_app` (the promotion preview with its blockers), `apply_resources` (the resource plan and its hash), the two bulk tools (the target list), and `rollback_app_to_deploy`, `set_app_sleep`, `set_app_load_balancer`, `clear_app_load_balancer` and `delete_model` (current against requested state). Destructive calls also say what is stopped or removed, and `unknown` where that cannot be read: `stop_database`, `drain_node`, `prune_system`, `apply_image_gc`, `apply_build_cache_prune`, `unbind_storage_bucket`, `teardown_preview`, `rollback_volume_snapshot` and `move_compose_stack`. Every other mutating tool answers `plannable: false` and is not run, so an agent knows to ask the user before calling it. Mutating tools do not accept a `dry_run` argument (the call is rejected before it reaches the API), except the bulk tools, which keep their own.

### Agent identity

Label a token as issued to an agent and every audit entry made with it records who it was:

```bash
levelrail-cli tokens create --name ci-agent --abilities read,deploy --agent deploy-bot --agent-description "ships main from CI"
levelrail-cli audit-log --agent deploy-bot
```

`--agent` sets the agent name (at most 64 characters, description at most 500). Audit entries from that token carry `agent_name`, and when the caller is `levelrail-mcp` also `agent_client`, the MCP client name and version it reported at initialize (self-reported, informational). `GET /api/v1/audit-log?agent=NAME`, the `list_audit_log` MCP tool's `agent` argument and `audit-log --agent` filter on it, and `tokens list` shows an AGENT column. The label changes nothing about what the token may do: a read-only agent token still cannot deploy, and that rejected request is not an audit entry (only permitted requests are recorded).

## Running a separately licensed AI assistant

`levelrail-mcp` works with any MCP-compatible AI assistant, including one licensed under terms (for example AGPL) that are incompatible with this project's Apache 2.0 license, or any third-party assistant you do not want coupled to this codebase.

That assistant must always run as its own, separately deployed service. It connects to Levelrail purely as an MCP client, over stdio (if co-located and it can spawn a subprocess) or over `--transport=http` (if it runs elsewhere). Its code must never be imported, vendored, copied into, or otherwise combined with this repository, regardless of transport. An integration is a boundary, not a merge.

## Troubleshooting

### MCP server fails to start with "cannot read credentials"

Likely cause: No API token is configured, or the token file is missing.

How to confirm: Check if credentials exist: `test -f ~/.config/levelrail-cli/credentials && echo found || echo missing`. Check the environment: `echo $APP_API_TOKEN` to see if a token is set there.

Fix: Either set the `APP_API_TOKEN` env var to your token, or run `levelrail-cli auth login --device` on the control plane machine to create a credentials file. The MCP server will pick it up on the next start.

Still stuck: See [API tokens](/identity-and-access#api-tokens) to create and manage tokens.

### MCP HTTP transport listening fails with "bind: permission denied"

Likely cause: You are trying to bind to a port below 1024 (which requires root), or the port is already in use.

How to confirm: Check what is using the port: `lsof -i :<port>` or `ss -tlnp | grep <port>`. Try a port above 1024: `levelrail-mcp --transport=http --listen=127.0.0.1:8090`.

Fix: Either use a port above 1024 (recommended), or run the command with `sudo`. If the port is already in use, pick a different port.

Still stuck: Run the server on localhost (127.0.0.1) instead of 0.0.0.0 to avoid needing high ports.

### MCP client cannot connect to remote server, "connection refused"

Likely cause: The MCP server is not running, or it is not listening on the address the client is using.

How to confirm: Check if the server is running: `curl http://<server-address>:<port>` should fail gracefully (not connection refused). Verify the listening address: look at the startup logs for `levelrail-mcp listening on` or check with `ss -tlnp | grep 8090`.

Fix: Start the MCP server if it is not running: `levelrail-mcp --transport=http --listen=0.0.0.0:8090` (or use a specific IP). Verify the client is using the same address and port. If the server is behind a firewall, ensure the port is open from the client's network.

Still stuck: Use `--listen=0.0.0.0:<port>` to listen on all interfaces (if secure), or put the server behind a reverse proxy with TLS.

### Tool execution returns untrusted output warning and no results

Likely cause: The tool's output contains untrusted data (logs, error messages, etc.), and the MCP server wrapped it with a safety notice.

How to confirm: The output will start with something like `<<<UNTRUSTED-DATA id=... source="...">>>` and contain a warning. The structured data under `_meta["levelrail/untrusted-output"]` is also sanitized.

Fix: This is intentional: the assistant must confirm it has read untrusted output before acting on it. The data is safe to read, only flagged as coming from an untrusted source (user logs, deployment output, etc.). The assistant's confirmation gate will pause before executing any action based on this data.

Still stuck: Pass a read-only token to the MCP server to prevent tool calls that might act on tainted data.

### Agent identity not appearing in audit log

Likely cause: The token was not created with the `--agent` flag, or the server is not using that token.

How to confirm: Check the token's agent field: `levelrail-cli tokens list | grep <token-id> | awk '{print $NF}'` should show the agent name. Check the audit log: `levelrail-cli audit-log --limit 10 | grep agent` should show entries with agent_name.

Fix: Create a new token with agent identity: `levelrail-cli tokens create --name my-bot --agent bot-name --abilities read,deploy`. Use that token in the MCP server.

Still stuck: See [Agent identity](/ai-assistant#agent-identity) for the token creation syntax.

## See also

- [Connect an AI assistant safely](/mcp-safe-setup), [MCP tools and write mode](/mcp), [MCP recipes](/mcp-recipes) and [MCP tool surface](/mcp-tool-surface): the other MCP pages.
- [ai-assistant-chat.md](/ai-assistant-chat): the in-app dashboard/CLI chat, a separate feature built on this same engine and confirmation gate, behind the `ai-chat` experimental flag.
- [identity-and-access.md](/identity-and-access): API tokens, abilities, and the audit log.
- [api-reference.md](/api-reference): every REST route the MCP tools wrap.
- [cli-reference.md](/cli-reference): `tokens create`/`list`/`revoke` and `auth login`.
