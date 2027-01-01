---
title: "MCP tool surface"
description: "Estimated model context cost of the Levelrail MCP tool list, by toolset, so you can choose which toolsets to enable."
---

Estimated model context cost of the MCP tool list. Tokens are estimated as characters divided by 4 over each tool's name, description and input schema JSON.

Regenerate with `go test ./internal/mcptools -run TestToolSurfaceDoc -update-surface`.

## By toolset

| Toolset | Tools | Est. tokens |
| --- | ---: | ---: |
| account | 5 | 264 |
| alerts | 16 | 1472 |
| apps | 44 | 3890 |
| audit | 3 | 459 |
| backups | 32 | 2198 |
| builds | 10 | 734 |
| canary | 4 | 368 |
| dashboards | 2 | 108 |
| databases | 28 | 1855 |
| deploys | 59 | 5617 |
| diagnostics | 6 | 480 |
| domains | 24 | 1896 |
| environments | 3 | 306 |
| flags | 2 | 126 |
| functions | 2 | 143 |
| git | 1 | 88 |
| global-environments | 2 | 150 |
| iac | 2 | 534 |
| iam | 8 | 480 |
| identity | 3 | 104 |
| images | 3 | 306 |
| imports | 1 | 147 |
| inbox | 1 | 50 |
| loadbalancer | 9 | 980 |
| logs | 15 | 1532 |
| metrics | 11 | 737 |
| migrate | 10 | 732 |
| models | 16 | 1527 |
| nodes | 29 | 2308 |
| notifications | 3 | 180 |
| orgs | 2 | 68 |
| pipelines | 4 | 419 |
| plugins | 4 | 184 |
| previews | 5 | 309 |
| registry | 3 | 192 |
| scheduled | 5 | 330 |
| search | 2 | 204 |
| security | 3 | 135 |
| settings | 3 | 110 |
| stacks | 4 | 438 |
| storage | 5 | 521 |
| system | 20 | 1025 |
| teams | 2 | 75 |
| templates | 2 | 129 |
| webhooks | 4 | 226 |
| **total** | **422** | **34136** |

## Default session (progressive disclosure)

`levelrail-mcp` lists only a small core plus `list_toolsets`, `enable_toolset` and `disable_toolset`. Enabling a toolset adds its tools for the rest of the session and sends `tools/list_changed`; the table above is what each toolset costs. `--all` (or `APP_MCP_ALL=1`), `--toolsets` and `--tool-profile` keep the static listing for clients without `list_changed` support. The mode and the token's abilities bound every call either way.

21 tools, 1760 estimated tokens (ratchet 3184, ceiling per toolset 7857).

- `cancel_deploy`
- `deploy_app`
- `diagnose_app_failure`
- `disable_toolset`
- `enable_toolset`
- `get_app`
- `get_app_env`
- `get_app_status`
- `get_attention`
- `list_apps`
- `list_deploys`
- `list_toolsets`
- `preflight_app`
- `query_logs`
- `rollback_app`
- `search`
- `set_app_domains`
- `set_app_env`
- `unset_app_env`
- `wait_for_deploy`
- `whoami`

## agent-core profile

Select with `--tool-profile agent-core` or `APP_MCP_TOOL_PROFILE=agent-core`. It is an allowlist independent of the read-only, standard and full modes; the API token's abilities still apply.

15 tools, 1437 estimated tokens (cap 4000).

- `cancel_deploy`
- `deploy_app`
- `diagnose_app_failure`
- `get_app_env`
- `get_app_status`
- `get_attention`
- `list_apps`
- `list_deploys`
- `preflight_app`
- `query_logs`
- `rollback_app`
- `set_app_domains`
- `set_app_env`
- `unset_app_env`
- `wait_for_deploy`
