---
title: "Terminal UI"
description: Run Levelrail from the terminal with a live, keyboard-driven UI for apps, databases, deploys, nodes, domains, alerts and backups.
"og:url": "https://docs.levelrail.com/cli-tui"
---

`levelrail-cli tui` is a k9s-style terminal UI for operators who live in the shell. It shows the same data as the dashboard, refreshes on its own, tails logs, and can restart, deploy, roll back, stop and start an app, always behind a typed-name confirmation.

```bash
levelrail-cli tui                  # uses your default profile
levelrail-cli tui --profile prod   # a named profile
levelrail-cli tui --read-only      # every action is disabled
```

It uses the same credentials, profiles and `--team` / `--project` scope as every other command, and only the public HTTP API, so a token with read access is enough to browse. It needs a real terminal: in a script or pipe it exits with an error and points you at `apps list` and `attention` instead.

## Views

| Key | View | Shows |
| --- | --- | --- |
| `1` | Apps | name, status, replicas, image, node, domains |
| `2` | Databases | engine, version, node, state, backup schedule |
| `3` | Deploys | recent deployments across all apps, with trigger, commit, age, duration |
| `4` | Nodes | status, address, scheduling, last seen |
| `5` | Domains | domain, owning app, TLS owner, kind |
| `6` | Alerts | the attention feed, critical first |
| `7` | Backups | recent backup attempts across databases and volumes |

The header shows the profile, server host and version, mesh health (`mesh:healthy/peers`, or `off`), and the incident and attention counts. Status colours follow the dashboard tones: green is healthy, red is failing or critical, yellow needs a look, grey is neutral or stopped, cyan is in progress.

## Key map

| Key | Action |
| --- | --- |
| `j` / `k`, arrows | move down / up |
| `g` / `G` | top / bottom |
| `ctrl-d` / `ctrl-u` | half page down / up |
| `1` to `7`, `tab`, `shift-tab` | switch view |
| `enter` | open the selected row (from Deploys it opens the related app; an alert opens its detail, and `enter` there opens the app) |
| `esc`, `q` | back (`q` quits from a top-level view) |
| `/` | filter rows, `enter` keeps it, `esc` clears it |
| `:` | command bar |
| `l` | tail logs for the selected app or database |
| `r` | restart the app |
| `d` | redeploy the app's current image |
| `b` | roll back to the newest earlier succeeded deploy |
| `x` / `o` | stop / start the app |
| `r` / `x` / `o` / `b` in Databases | restart, stop, start, or back up the selected database now |
| `X` | cancel the selected queued, held or running deploy (Deploys view or an open deploy) |
| `x` / `o` in Nodes | cordon / uncordon the selected node |
| `D` in Nodes | show the drain plan of the selected node, then drain it |
| `a` | deploys waiting for approval |
| `?` | help |
| `ctrl-c` | quit |

In the logs view: `j`/`k` scroll, `g`/`G` jump to top and bottom, `f` toggles follow, `c` clears the buffer. Lines are coloured by level (error red, warn yellow, info cyan, debug grey).

## Command bar

Press `:` then one of the following. The app name is optional when an app is selected.

```
:deploy [app]    :restart [app]    :rollback [app]    :stop [app]    :start [app]
:logs [name]     :apps  :databases  :deploys  :nodes  :domains  :alerts  :backups
:approvals
:help            :q
```

## Database actions

In Databases (`2`), from the list or an open database, `r` restarts, `x` stops, `o` starts and `b` backs up now. A backup goes to the database's scheduled target, or to the only backup target if there is just one. With several targets and no schedule, use `backups trigger <database> --target ID`.

## Deploy and node actions

In Deploys (`3`), or on an open deploy, `X` cancels a queued, held or running deploy after you type the app name. A deploy that has already cut over can no longer be canceled; roll back instead.

In Nodes (`4`), from the list or an open node, `x` cordons the node so no new apps are placed on it and `o` uncordons it. Both ask you to type the node name. Cordoning does not move what already runs there.

`D` drains the node: the TUI shows where each app and database would go and which stay, then asks for the node name. Progress and blocked resources stay on that screen; leaving it does not stop the drain.

## Alerts

In Alerts (`6`), `enter` opens an alert with its full text, the suggested action and the CLI command. It is read only.

## Approvals

Press `a` or run `:approvals` to list the deploys waiting for a decision. `y` approves after you type the app name, `n` rejects after you give a reason, `R` reloads the list. The server applies its usual rules: you cannot approve your own request, and when it asks for a step-up confirmation the terminal UI does not collect it and points you to the dashboard's `/approvals` page. `--read-only` lets you list but not decide.

## Confirmation and read-only mode

Every action that changes state asks you to type the app, database or node name before it runs. A mismatch changes nothing, and `esc` cancels. `--read-only` removes the action keys and the mutating commands entirely and shows a `[READ-ONLY]` banner in the header.

Secrets, environment values and tokens are never fetched or shown in the TUI. To reveal a value, use the dashboard.

## Options

| Option | Default | Meaning |
| --- | --- | --- |
| `--read-only` | off | disable restart, deploy, rollback, stop, start, cancel, cordon and drain |
| `--refresh DURATION` | `2s` | refresh interval, minimum `2s` (also `APP_TUI_REFRESH`) |
| `APP_TUI_LOG_BUFFER` | `2000` | log lines kept in memory per stream |
| `NO_COLOR` | unset | any non-empty value turns colours off |

Apps, deployments and alerts refresh every interval with one batched list call each. Databases, nodes, domains, backups, mesh and the server version refresh every fifth interval. A request that is still running is never started twice, and a section that fails keeps its last data and shows the error when it has nothing else to show.

## Related pages

- [CLI reference](/cli-reference) lists every command and flag.
- [CLI output formats](/cli-output) covers `--output` and `--query` for scripts.
- [CLI console](/cli-console) is the line based interactive prompt.
