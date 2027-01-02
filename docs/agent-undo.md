---
title: Undo for agent actions
description: Which destructive MCP tools can be undone, and which cannot.
---

# Undo for agent actions

12 of 38 destructive agent tools have a tested undo.

| Tool | Undo |
|------|------|
| `abort_canary` | `start_canary` with the same image and weight. Stages start over. |
| `clear_app_load_balancer` | `set_app_load_balancer` with the config read before clearing. |
| `delete_domain_wellknown_file` | `set_domain_wellknown_file` with the content read before deleting. |
| `pause_database_backup` | Call it again with `paused=false`. Missed runs are not made up. |
| `start_canary` | `abort_canary`, until the canary is promoted. |
| `stop_database` | `start_database`. Data is kept. |
| `unbind_storage_bucket` | `bind_storage_bucket` with the same env prefix. |
| `update_scheduled_task` | Call it again with the earlier values. Runs already made stay. |
| `promote_canary` | `rollback_app_to_deploy` to the earlier deploy. The canary is not restarted. |
| `rollback_app` | `rollback_app_to_deploy` to the newer deploy. |
| `rollback_app_to_deploy` | Call it again with the newer deploy. |
| `rollback_release_group` | `rollback_app_to_deploy` for each app. |

"Tested" means a test runs the reversing step and checks that the state came back. The tests check the control plane's stored state, not a running container.

Some other tools have a way back that no test proves yet, and the rest have none. Deletes made with `bulk_delete_apps` cannot be undone. Read the per-tool list in `internal/mcptools/destructive_undo_test.go` before you let an agent run destructive tools. That test fails when a new destructive tool has no entry.
