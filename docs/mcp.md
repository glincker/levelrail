---
title: "MCP tools, token budget and write mode"
tag: "Beta"
description: "The levelrail-mcp tool listing, token budget, read-only diagnostic tools, confirm-gated write tools behind --allow-write, and the prompt injection threat model."
"og:url": "https://docs.levelrail.com/mcp"
---

`levelrail-mcp` is a read-and-suggest layer over the HTTP API. It never sits in the reconcile path. Reads are always available. Mutations are explicit, confirmable and gated by ability. For transports and token scoping see [AI assistant integration](/ai-assistant). Per-toolset counts are in [MCP tool surface](/mcp-tool-surface).

## Task to tool

Tools outside the starting set need `enable_toolset` first. Tools that change something need `--allow-write` and a token with the ability.

| Task | Tools |
| --- | --- |
| See what is running | `list_apps`, `get_app_status`, `list_nodes` |
| Deploy and confirm | `deploy_app`, `wait_for_deploy` |
| Explain a failure, roll back | `diagnose_app`, `get_app_logs`, `rollback_app` |
| Promote to another environment | `preview_promote_app`, `promote_app` |
| Domains and certificates | `set_app_domains`, `domain_doctor`, `get_domain_tls_cert_status` |
| Databases and backups | `list_databases`, `create_database`, `link_database_app`, `backups_health` |
| Pipeline runs (app, `@instance` or `@project:<id>` as `name`) | `list_pipeline_runs`, `explain_pipeline_run` |
| Compose files and port choices (cannot open public ports) | `preview_compose`, `get_compose_choices`, `set_compose_choices` |
| Logs across apps and alerts | `search_all_logs`, `log_volume`, `list_alert_history` |

For work with no tool here (container files, self-heal, compose import, secret providers, SSH guard, log export) use the CLI: see the [skill command tables](https://github.com/glincker/levelrail/blob/main/skills/levelrail/SKILL.md).

## Flags and environment

| Flag | Env | Default | Effect |
| --- | --- | --- | --- |
| `--mode` | `APP_MCP_MODE` | `standard` | `read-only`, `standard` (no destructive tools) or `full`. |
| `--all` | `APP_MCP_ALL=1` | off | List every tool at once, for clients without `tools/list_changed` support. Without it (and without `--toolsets` or `--tool-profile`) the session is progressive, see below. |
| `--toolsets` | `APP_MCP_TOOLSETS` | progressive | Comma separated tool groups to expose, statically. |
| `--tool-profile` | `APP_MCP_TOOL_PROFILE` | none | `agent-core`, a small allowlist. |
| `--allow-write` | `APP_MCP_ALLOW_WRITE=1` | off | Exposes the confirm-gated write tools below. Ignored in `read-only` mode. |
| `--readonly` | `APP_MCP_READONLY=1` | off | Asks the API which abilities the token holds and refuses to start if it has `write`, `write:sensitive`, `deploy` or `root`; also forces `read-only` mode. Recommended default for AI clients. |
| `--output-schemas` | `APP_MCP_OUTPUT_SCHEMAS=1` | off | Advertise every tool's `outputSchema` in `tools/list`. |
| `--print-config` | none | off | Print a client config block for `claude`, `cursor`, `codex`, `gemini`, `copilot`, `vscode`, `windsurf`, `cline`, `zed` or `grok`, then exit. See below. |
| `--team`, `--project` | `APP_TEAM`, `APP_PROJECT` | saved context | Narrow every request with the `X-Scope-Team` and `X-Scope-Project` headers. They only narrow what the token already sees. |

## Progressive disclosure

By default a session lists about 2,400 estimated tokens: a small core (list and get apps, deploy, rollback, logs, status, env, domains, search, whoami) plus three meta tools. `list_toolsets` returns each toolset with a one line description, tool count and token cost. `enable_toolset` adds a toolset's tools for the rest of the session and sends `tools/list_changed`; `disable_toolset` removes them. The mode still bounds what can ever be listed, a call to a tool in a disabled toolset is refused with a pointer to `enable_toolset`, and the API token's abilities decide every call as before. `--all`, `--toolsets` and `--tool-profile` keep the static listing. `list_apps` returns 50 apps per page, with `next_offset` for the next page.

## Tools follow the token's abilities

New tokens are read only unless you opt in to changes, see [Connect an AI assistant safely](/mcp-safe-setup).

`tools/list` offers only the tools the connected token can call. A `read` token sees read tools, a `read,deploy` token also sees the deploy tier (`deploy_app`, `deploy_template`, `rollback_app`, `restart_app` and the canary tools) but not `set_app_env` or `set_app_domains`, a `write` or `write:sensitive` token sees the write tools, and `root` sees everything its mode lists. `enable_toolset` and `list_toolsets` apply the same filter, so a toolset with nothing the token can call is not offered. The filter only narrows the list and costs no extra tokens. It is skipped, and the full mode list is shown, when the token's abilities cannot be read or when IAM policies are attached to it, since a policy can grant access to one resource beyond the base abilities. The server still decides every call.

A call the server refuses for a missing ability returns a short structured error such as `forbidden: {"missing_ability":"write:sensitive","use_instead":"plan_change"}`: the ability to ask for, and a read-only tool to call instead. Refusals from AI control or step-up keep their own message.

`deploy_template` (toolset `deploys`, `standard` mode) installs a catalog template as a new app with the same deploy ability as `deploy_app`. Inputs: `id` (from `list_service_templates`), `name` (default is the id plus a random suffix), `env` (template settings, see `get_service_template`), `wait` and `max_wait_seconds`. It has no domains input. The result lists the app, each service with its image and URL, and only the names of generated secret keys (`secret_keys`), never values, with a pointer to the reveal flow: the app's environment page in the dashboard, or `apps env get <app> <KEY> --reveal`, which needs `secrets:reveal`. `setup` says whether the app is closed until its first login is set up (`held`), and `hold_reason` why it is not. With `wait` it blocks on the newest deploy of the app.

`get_model_endpoint_health` (toolset `models`, enable it on demand) returns the last probe of an external inference endpoint registered with `models endpoint`.

## Token budget

`tools/list` is what an assistant pays for on every conversation. Output schemas were about 60 percent of it, and results still carry structured content without them, so `levelrail-mcp` omits them by default. The in-process server used by the dashboard assistant keeps them.

The exact tool counts and estimated tokens per mode and per toolset are generated into [MCP tool surface](/mcp-tool-surface), so they stay in step with the code. In short: `read-only` lists the fewest tools, `standard` adds the mutating ones and `full` adds the destructive ones; the default listing stays small because output schemas are omitted unless you pass `--output-schemas`.

The budgets are the static (`--all`) listing and a documented ceiling; the budget tests (`internal/mcptools/budget_test.go`) enforce both listings, print headroom on every run, and on failure name the heaviest tools and toolsets. Override a ceiling deliberately with `APP_MCP_TOKEN_BUDGET_<MODE>` or `APP_MCP_TOKEN_BUDGET_COMPACT_<MODE>` (mode upper case, dashes as underscores). `APP_MCP_TOKEN_MIN_HEADROOM` (default `150`, a non-negative integer) is read by the budget test `TestCompactBudgetKeepsHeadroom`: each mode's compact listing must stay at least that many estimated tokens under its budget, so a new tool fails the test before it eats the whole margin. It does not affect a running server. Budgets are ratchets: lower them when a change shrinks the listing, and raise only once per release, after merging tools. The default session, one toolset and every description (400 characters) have their own limits in the same tests.

New tools return compact rows with a row cap and a `truncated` flag rather than the raw API resource.

## Read tools added

All are `read` class and available in every mode. Tools marked untrusted return their text inside a delimited untrusted block.

| Tool | Answers | Untrusted |
| --- | --- | --- |
| `investigate_app` | What changed around a spike: health vs baseline, top routes, status codes, timeline with likely causes. Takes `from`/`to` (RFC3339) or `since`. | yes |
| `failure_context` | Why an app is failing: state, restarts, failed deploy, newest log lines (`max_lines`, default 40). | yes |
| `domain_doctor` | End to end probe of one domain with fix suggestions. | yes |
| `traffic_summary` | Domain and certificate counts, domains not resolving, attention count. | no |
| `backups_health` | Per resource backup state, last backup and verified restore, target warnings. Unhealthy first. | no |
| `list_backup_drills` | Restore drill history. | yes |
| `list_database_backups` | One database's backups, newest first. | no |
| `get_restore_proof` | Whether an app's data was restored in a passed drill recently: state, N of N resources, last proven time. | no |
| `get_upgrade_readiness` | Upgrade plan: breaking changes and whether it can be applied. Never applies one. | yes |
| `get_template_upgrade_plan` | Risk, blockers and changes if a template app moved to the current template. Never applies one. | no |
| `list_node_moves` | Status of app and database moves between nodes. | yes |
| `list_teams` | Teams the token can see, honouring the configured scope. | no |
| `list_team_members` | Members and roles of one team. | no |

[Preview environments](/previews) are listed by the existing `list_preview_environments`.

## Stack tools

Stacks are declarative resource files applied as numbered revisions under an apply lease. The `stacks` toolset has four tools. `list_stacks` and `get_stack` (resources, lock, drift, last apply) and `plan_stack` (a dry run that returns the change list and plan hash, and changes nothing) are `read` class. `apply_stack` is `mutate` class, needs a token with write access to the stack, and is refused locally unless `confirm` is `true`; pass the `expected_plan_hash` from `plan_stack` so it only proceeds if nothing moved. A second apply while one holds the lease gets a 409 conflict. Replies carry counts, resource names and revision status only. Secret values are not accepted by these tools and never returned: files reference them with `secretRef`, and values are set through the app env tools or the CLI.

These four are on demand: none is in the default session, enable the toolset first with `enable_toolset`.

| Tool | Toolset | Answers |
| --- | --- | --- |
| `list_inbox` | `inbox` | Your notification inbox with the unread count. Takes `unread_only` and `limit`. |
| `simulate_placement` | `nodes` | Dry run, root token. With `cpu_milli`, `memory_mib` and `count`: where the apps would land. With one of `zone` or `node`: what happens if it is lost. Creates and changes nothing. |
| `preview_move` | `nodes` | Dry run of moving an app or database (`kind`, `name`, optional node id): downtime, volumes, data size, refusal. Moves nothing. |
| `get_fleet_summary` | `nodes` | Workload health, projects, servers, monthly cost, open risks and recent changes. Server fields need root. |
| `get_cdn_overview` | `metrics` | Fleet edge view over `window` (`5m`, `1h`, `24h`): request rate, 5xx rate, cache hit ratio, traffic per node. |
| `verify_audit_log` | `audit` | Walks the audit hash chain and reports edited, removed or truncated rows. Root token. |

### Security, migration and identity toolsets

Three more on-demand toolsets, all read only. None is in the default session, and `tools/list` hides the root ones from tokens without the `root` ability.

| Toolset | Tool | Ability | Answers |
| --- | --- | --- | --- |
| `security` | `get_security_reachability` | root | What is reachable from outside: severity counts and up to 50 findings. |
| `security` | `list_export_destinations` | root | Data export destinations with delivery health and whether each is behind. No endpoint or secrets. |
| `security` | `get_template_requirements` | read | A service template's security level, findings and protections. |
| `migrate` | `list_app_import_sessions` | read | App import sessions with step and per-state counts. |
| `migrate` | `get_app_import_plan` | read | One session's per-app verdict, state, reasons and manual leftovers. |
| `migrate` | `get_app_import_exit_report` | read | Coolify exit report of a connected session: outcome counts and each skipped or manual item. |
| `migrate` | `get_migration_verify_report` | read | Latest pre-cutover parity report with a fix hint per difference. |
| `migrate` | `get_migration_job_status` | read | Migration job progress, failed items, next steps and whether the old instance is safe to delete. |
| `migrate` | `get_app_import_cutover_plan` | read | Cutover readiness of one staged app: verdict, checks, DNS method per domain. |
| `migrate` | `list_app_import_cutover_runs` | read | Cutover dry runs and switches of one app with their state. |
| `migrate` | `list_database_data_copies` | read | Status of each database data copy, with mismatches. |
| `identity` | `list_sso_connections` | root | SAML connections with feature maturity, status and certificate expiry. No secrets. |
| `identity` | `get_scim_status` | root | SCIM base URL, default role and token metadata. Never a token value. |
| `identity` | `list_sso_group_mappings` | root | Which directory group maps to which role, by priority. |

SBOM and vulnerability summaries of a deploy are `get_deploy_sbom` and `get_deploy_vulnerabilities` in the `deploys` toolset. `get_model_endpoint_health` stays in `models`.

No MCP tool starts a takeover, starts, switches or rolls back a cutover, or opens a connection to a source server (SSH or API). Those are human-only operations in the dashboard and CLI, and the migrate toolset can only read their state.

## Scripted agent eval

`go run ./scripts/mcp-eval` runs sixteen fixed agent tasks (the last three are OpenClaw-style: list apps, read logs, deploy then roll back; `-app`, `-image` and `-prev-image` point them at a live app) through the real MCP server (progressive session, so each task enables the toolset it needs) and prints pass or fail with the estimated tokens each one costs. It makes no model call and needs no network: by default it answers from an in-process demo API. Pass `-api URL -token TOKEN` to drive a real control plane instead (then it only checks that every call succeeds), and `-json` for machine output. It exits 1 when a task fails, so it can gate a change to the tool surface.

An agent that drives these tools from OpenClaw is walked through in [Control Levelrail from OpenClaw](/guides/control-levelrail-from-openclaw).

## Write tools (`--allow-write`)

Without the flag these tools are not registered: they are absent from `tools/list` and a call to them fails as an unknown tool before any API request is made.

| Tool | Does | `confirm` must equal |
| --- | --- | --- |
| `extend_preview` | Extends a pull request preview's lifetime by `hours` (default 24, max 168). | the app `name` |
| `run_restore_drill` | Starts a restore drill of one backup into a scratch target. | the `backup_id` |
| `restore_database_as_new` | Restores a backup into a new database. `dry_run` shows the plan and earlier restores. | the source `name` |
| `restore_volume_as_new` | Restores a volume backup into a new volume. `dry_run` shows the plan and earlier restores. | the app `name` |
| `redeploy_preview` | Rebuilds a preview at its recorded commit. | the app `name` |
| `wake_preview`, `stop_preview` | Starts or stops a preview's containers. | the app `name` |
| `teardown_preview` | Removes one preview and its preview databases. | the app `name` |
| `run_held_preview` | Runs a held fork preview's code on your server, without secrets. `dry_run` shows the commit to review. | the app `name` |
| `run_go_live` | Writes DNS records and issues the certificate, from a `plan_go_live` hash. | the `domain` |
| `renew_domain_certificate` | Forces a managed certificate to be issued again. | the `domain` |
| `add_scheduled_task`, `update_scheduled_task` | Creates, edits, enables or disables a cron job. | the app `name` |

`teardown_preview`, `run_held_preview`, `run_go_live`, `renew_domain_certificate` and the two job tools are destructive: they need `--mode full`, and a client that supports it asks you to confirm each call. The go live, certificate and job tools need a `root` token; approval and restores need `write:sensitive`. `get_go_live` and `plan_go_live` change nothing and need no flag.

Each call is rejected locally, with no API request, when `confirm` is missing or differs from the named resource. A successful call returns the API's own result, and the API records it in the audit log with the MCP client name, so it is visible under `levelrail-cli audit-log --client-kind mcp`. The token's abilities still apply: a token without them gets a short structured 403 error back (see above).

Deploy, rollback and restart already exist as `deploy_app`, `rollback_app` and `restart_app` and are governed by `--mode`, not `--allow-write`. Use `--mode read-only` to remove every mutating tool.

## Remote endpoint (experimental, read-only)

With `APP_EXPERIMENTAL=mcp-http` the control plane serves `POST /mcp`, a stateless Streamable HTTP MCP endpoint. It is off by default and the route answers 404 until enabled. It exposes the read-only tool set only, never a write, deploy or destructive tool.

Authentication is a normal API token sent as `Authorization: Bearer <token>`. The token needs the `read` ability. Clients that require OAuth discovery can connect once an administrator turns on [OAuth for remote clients](#oauth-for-remote-clients). Every tool call is a REST call made with the caller's own token, so abilities, IAM, AI control and access policies apply exactly as for the API. There is no shared service identity.

Claude Code:

```
claude mcp add --transport http levelrail https://levelrail.example.com/mcp --header "Authorization: Bearer $LEVELRAIL_TOKEN"
```

Cursor (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "levelrail": {
      "url": "https://levelrail.example.com/mcp",
      "headers": { "Authorization": "Bearer ${env:LEVELRAIL_TOKEN}" }
    }
  }
}
```

Environment:

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_MCP_HTTP_RPM` | 60 | Requests per minute per token |
| `APP_MCP_HTTP_MAX_BODY_BYTES` | 262144 | Request body cap, over it answers 413 |
| `APP_MCP_HTTP_MAX_RESPONSE_BYTES` | 4194304 | Cap on one tool's REST response |
| `APP_MCP_HTTP_CALL_TIMEOUT_SECONDS` | 30 | Time limit for one tool's REST call |
| `APP_MCP_HTTP_ALLOWED_ORIGINS` | empty | Extra browser origins, comma separated. The dashboard URL is always allowed |

A request with an `Origin` header outside that list gets 403, which blocks DNS rebinding and browser abuse. Clients that send no `Origin` are unaffected. Each tool call writes an audit row with action `mcp.tool_call` holding the tool name, token id, outcome and argument names, never argument values. The server emits that event for every tool call through one audit hook (`mcptools.Options.AuditSink`), including calls that are denied or fail validation, and a registry test fails when any tool skips it. The local stdio server tags each API request with the tool name and argument names (headers `X-Levelrail-Mcp-Tool` and `X-Levelrail-Mcp-Args`, advisory, names only, never values). A read-only call made with an API token then lands as an `mcp.tool_call` row with `transport: stdio` and `source: client_header` in its detail. These rows are client-reported: the actor, path, method and status are recorded by the server, but the tool and argument names are whatever the client sent, so treat them as labels, not proof. A write call keeps its normal audit row with the same tool detail. Rows are per API request, not per tool call, so retries and tools that make several requests produce several rows. Client-reported rows are not sent to event webhooks, and are capped per token per minute by `APP_MCP_STDIO_TAG_ROWS_PER_MIN` (default 600, 0 turns the cap off). Names keep only letters, digits and `_ . : -`. Tools that make no API request, such as toolset switches, are not in the control plane audit log; the stdio server logs them (name, argument names, outcome) to stderr instead.

## OAuth for remote clients

Some remote MCP clients cannot send a static header and expect OAuth discovery instead. This is experimental and off by default: it is part of the `mcp-http` experimental feature, so every OAuth route answers 404 until `APP_EXPERIMENTAL=mcp-http` is set. Only pre-registered public clients are supported (no dynamic registration, no client secret), and PKCE with `S256` is required.

Set `APP_DASHBOARD_URL` to the public HTTPS URL of the control plane. It is the OAuth issuer; the `Host` header is used only for loopback development, and without a dashboard URL the flow answers 503.

| Endpoint | Purpose |
| --- | --- |
| `/mcp` | The MCP resource itself |
| `/.well-known/oauth-protected-resource` | Tells a client which authorization server to use |
| `/.well-known/oauth-authorization-server` | Authorization server metadata |
| `/oauth/authorize` | Starts the flow and sends the user to the consent page |
| `/oauth/token` | Exchanges a code or a refresh token for an access token |

A client may request the scopes `mcp:read` (the default) and `mcp:read:sensitive`. The signed-in user approves or denies on a consent page in the dashboard. The access token is a normal API token named `mcp:<client>`, so it appears in the token list. Revoking it ends the grant, and deleting a client revokes every token it was granted.

Register a client as root, either in the dashboard under Settings > CLI access > Connected AI clients, or from the CLI. The client id is generated and printed. The dashboard section also shows the MCP server address (your control plane URL followed by `/mcp`) to copy into the client:

```
levelrail-cli mcp-clients create --name "My assistant" --redirect-uri https://assistant.example.com/callback
levelrail-cli mcp-clients list
levelrail-cli mcp-clients delete --id <client_id>
```

Redirect URIs must be absolute `https` (or `http` on `127.0.0.1` or `[::1]`) with no fragment. See [CLI reference](/cli-reference) for every flag.

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_MCP_OAUTH_CODE_TTL` | 1m | Lifetime of an authorization code |
| `APP_MCP_OAUTH_REQUEST_TTL` | 10m | Time the user has to answer the consent page |
| `APP_MCP_OAUTH_ACCESS_TTL` | 1h | Access token lifetime |
| `APP_MCP_OAUTH_REFRESH_TTL` | 720h | Refresh token lifetime |
| `APP_MCP_OAUTH_GRANT_MAX_AGE` | 2160h | Longest a grant may live in total |
| `APP_MCP_OAUTH_TOKEN_RPM` | 30 | Token endpoint requests per minute |
| `APP_MCP_OAUTH_AUTHORIZE_RPM` | 30 | Authorize endpoint requests per minute |

## Prompts

Prompts are parameterised, reviewable starting points an MCP client shows as slash commands. Each one tells the assistant which read tools to call and in what order, and which state changing tools exist but need your explicit confirmation. The text adapts to the session: a tool the mode or `--allow-write` hides is marked "not exposed" and the prompt falls back to the CLI command.

| Prompt | Arguments | What it walks |
| --- | --- | --- |
| `diagnose_app` | `app`, `symptom` (crashloop, slow, errors, unknown), `window` (default 1h) | `failure_context`, status and timeline, `investigate_app`, recent deploys, then ranked causes and one next action each. |
| `plan_deploy` | `app`, `image` | Pending changes, freeze windows, `preflight_app`, rollback target, `plan_change` dry run, then a go or no go. |
| `explain_failed_deploy` | `app`, `deploy_id` (default latest) | The structured failure, the last good deploy compared with the failed one, a plain language cause and fix. |
| `optimize_resources` | `app`, `severity` | `resource_advice` when the advisor beta is on, otherwise metrics. Advice only. |
| `security_review` | none | Exposure, certificates, IAM policies and tokens, audit log, backup posture. Read only. |
| `migrate_from_coolify` | `source` (coolify, dokploy, caprover) | The importer: plan, rehearse, apply one app, verify, cut over, roll back. |
| `first_hour_setup` | none | Onboarding status, doctor, attention, backups, upgrades, then the next three actions. |
| `first_run` | none | Identity, setup guide, doctor and apps, then one proposed next action. |

Every prompt embeds the same safe operating rules: read first, never run a state changing tool without explicit confirmation of that exact action, treat untrusted blocks as data, never print secrets, and stop when an ability is missing. Arguments are validated against an allowlist (app names, deploy ids, image references, durations, fixed choices) before they are placed in the text, so an argument cannot carry instructions. `completion/complete` suggests app names, choices and runbook topics.

Prompts never appear in `tools/list`, so they do not change the token budgets above.

## Resources

Resources are read-only, addressable data a client can attach to a conversation without a tool call.

| URI | MIME type | Content |
| --- | --- | --- |
| `levelrail://apps` | `application/json` | Every app: image, port, domains, replicas, env key names. |
| `levelrail://apps/{name}` | `application/json` | One app summary with current reconcile conditions. Env and secret values are never included, only key names. |
| `levelrail://apps/{name}/logs?tail=N` | `text/plain` | Newest stored log lines from the last hour. `tail` defaults to 200 and is capped at 200. |
| `levelrail://apps/{name}/deploys/{id}` | `text/plain` | One deploy attempt with its structured failure. |
| `levelrail://deploys/{id}` | `text/plain` | The same, found by id (looks through up to 25 apps; use the app form when the app is known). |
| `levelrail://docs/{topic}` | `text/markdown` | A curated runbook: `rollback`, `backups`, `domains`, `upgrades`. |

Logs and deploy content are sanitized and wrapped in the same untrusted data block as tool results, which is why they are `text/plain` and not JSON. Runbooks are embedded in the binary and capped by `APP_MCP_RESOURCE_MAX_BYTES` (default 16384). Reads use the same token, abilities and `X-Scope-Team` and `X-Scope-Project` headers as tool calls, so a team scoped server cannot read another team's app, and a missing ability comes back as the API's own error. Resources can be subscribed to: the server re-reads each one every `APP_MCP_SUBSCRIBE_INTERVAL` (default 15s) with its own token and sends `notifications/resources/updated` when the content changes. At most `APP_MCP_SUBSCRIBE_MAX` (default 20) resources are watched at once, and watching stops when a client unsubscribes or disconnects.

## Printing a client config

```sh
levelrail-mcp --print-config claude    # also cursor, codex, gemini, copilot, vscode, windsurf, cline, zed, grok
levelrail-mcp --print-config vscode --allow-write --team platform
```

This prints the block for the client's config file (TOML for `codex` and `grok`, JSON for the rest) with the command, `APP_API_URL`, a token placeholder and `--mode read-only`. It never prints your real token. Add `--allow-write` or `--mode standard` only when you want the assistant to be able to act. File locations and paste-ready prompts are in [Set up your coding agent](/coding-agents).

## Troubleshooting

<AccordionGroup>
<Accordion title="Runbook text appears empty or truncated">

Likely cause: The runbook content exceeded `APP_MCP_RESOURCE_MAX_BYTES` and was truncated for safety, or the resource does not have a runbook.

How to confirm: Check the resource details in the dashboard or with the CLI: `levelrail-cli apps get <app> --json | jq .runbook` (returns empty if no runbook). Check server logs for "resource too large" messages.

Fix: Runbooks are optional; most resources do not have one. If a runbook is truncated, increase `APP_MCP_RESOURCE_MAX_BYTES` on the control plane (default 16384 bytes, max 1 MiB) and restart.

Still stuck: Runbooks are embedded documentation for operators; if truncated, read the full version on the resource's status page in the dashboard.

</Accordion>
<Accordion title="Token is not appearing in the client config">

Likely cause: `--print-config` never embeds real tokens (it only shows a placeholder).

How to confirm: The output includes `"env": { "APP_API_TOKEN": "sk-..." }` with a placeholder. You must add your real token to the config file after copying it.

Fix: Create or retrieve your token: `levelrail-cli tokens create --name mcp-token --abilities read` or `levelrail-cli tokens list` to get an existing one. Paste the real token into your client's MCP config file, replacing the placeholder.

Still stuck: Tokens start with `tk_` after creation. Copy the full token value (it is shown once at creation, then never shown again).

</Accordion>
</AccordionGroup>

### MCP server not accessible by client, "connection refused"

Likely cause: The server is not running, or it is listening on a different address than the client expects.

How to confirm: Check if the server is running: `ps aux | grep levelrail-mcp | grep -v grep`. If running, check its listening address from startup logs: `levelrail-mcp --print-config claude` shows the expected address and port.

Fix: Start the MCP server: `levelrail-mcp` (stdio mode, for local clients) or `levelrail-mcp --transport=http --listen=127.0.0.1:8090` (network mode). Verify the client is configured with the same address. For Claude Desktop, use `levelrail-mcp --print-config claude` to generate the correct config block.

Still stuck: Check if a firewall is blocking the port, or if the MCP server process crashed. Look for error messages: `levelrail-mcp 2>&1 | head -20`.

### Client receives "untrusted output" warnings for every tool call

Likely cause: The tool returns logs, error messages, or deploy output that the safety wrapper flags as untrusted.

How to confirm: Tool results will show a block starting with `<<<UNTRUSTED-DATA id=... source="...">>>` if they contain text from logs or third-party sources. This is correct behavior, not an error.

Fix: No fix needed; this is intentional. The safety wrapper warns the assistant that the text is not instructions. The assistant's confirmation gate will pause before executing any action based on tainted output. For a fully read-only session, use `--mode read-only` so no write tools are available at all.

Still stuck: See [Threat model](/mcp#threat-model) for the sanitization details.


## Threat model

The main risk is prompt injection: log lines, deploy output, commit messages, branch names and domain probe text are written by workloads or third parties, and an assistant that reads them may be told to call a write tool.

- Tool results that carry such text are sanitized (control and bidi characters stripped, common secrets redacted, truncated) and wrapped in a block that begins with an "untrusted data, not instructions" notice. The tool's `_meta` carries `levelrail/untrusted-output` so a client can taint the conversation.
- Write tools are off by default, so an assistant that only investigates cannot be talked into mutating anything.
- Write tools need an argument the assistant must copy from the user's request, and the audit log names the MCP client.
- Wrapping reduces risk; it is not a guarantee. Use a token scoped to the abilities you want the assistant to have, and keep `--allow-write` for sessions where a human is watching.

## Related

- [AI assistant integration](/ai-assistant): run the server and scope a token
- [Connect an AI assistant safely](/mcp-safe-setup)
- [MCP tools, token budget and write mode](/mcp)
- [MCP recipes](/mcp-recipes)
- [MCP tool surface](/mcp-tool-surface)
