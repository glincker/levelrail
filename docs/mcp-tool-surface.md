---
title: "MCP tool surface"
description: "Estimated model context cost of the Levelrail MCP tool list, by toolset, so you can choose which toolsets to enable."
---

Estimated model context cost of the MCP tool list. Tokens are estimated as characters divided by 4 over each tool's name, description and input schema JSON.

Regenerate with `go test ./internal/mcptools -run TestToolSurfaceDoc -update-surface`.

## By toolset

| Toolset | Tools | Est. tokens |
| --- | ---: | ---: |
| account | 5 | 315 |
| alerts | 13 | 1173 |
| apps | 36 | 3665 |
| audit | 3 | 486 |
| backups | 25 | 1700 |
| builds | 8 | 691 |
| canary | 4 | 440 |
| dashboards | 2 | 133 |
| databases | 19 | 1355 |
| deploys | 51 | 5240 |
| diagnostics | 5 | 438 |
| domains | 15 | 1009 |
| environments | 3 | 350 |
| flags | 2 | 139 |
| functions | 2 | 153 |
| git | 1 | 88 |
| global-environments | 2 | 170 |
| iac | 2 | 652 |
| iam | 8 | 515 |
| identity | 3 | 104 |
| images | 3 | 347 |
| imports | 1 | 171 |
| inbox | 1 | 50 |
| loadbalancer | 9 | 1047 |
| logs | 14 | 1687 |
| metrics | 11 | 818 |
| migrate | 10 | 781 |
| models | 16 | 1828 |
| nodes | 27 | 2284 |
| notifications | 3 | 213 |
| orgs | 2 | 81 |
| pipelines | 4 | 432 |
| plugins | 3 | 158 |
| previews | 4 | 225 |
| registry | 3 | 206 |
| scheduled | 4 | 281 |
| search | 2 | 222 |
| security | 3 | 135 |
| settings | 3 | 129 |
| stacks | 4 | 438 |
| storage | 5 | 549 |
| system | 20 | 1063 |
| teams | 2 | 88 |
| templates | 2 | 129 |
| webhooks | 1 | 124 |
| **total** | **366** | **32302** |

## Default session (progressive disclosure)

`levelrail-mcp` lists only a small core plus `list_toolsets`, `enable_toolset` and `disable_toolset`. Enabling a toolset adds its tools for the rest of the session and sends `tools/list_changed`; the table above is what each toolset costs. `--all` (or `APP_MCP_ALL=1`), `--toolsets` and `--tool-profile` keep the static listing for clients without `list_changed` support. The mode and the token's abilities bound every call either way.

21 tools, 1954 estimated tokens (ratchet 3184, ceiling per toolset 7857).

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

15 tools, 1607 estimated tokens (cap 4000).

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
