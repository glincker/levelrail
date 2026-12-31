---
title: "Terminal session recording"
tag: "Beta"
description: Record the output of terminal sessions on your apps, replay it later, and control how much is kept.
"og:url": "https://docs.levelrail.com/terminal-recording"
---

Keep a record of what happened in an app's terminal. Recording is off by
default.

This feature is in beta. It has not been run on a real host yet.

## Turn it on

| Setting | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `terminal.recording.enabled` | `APP_TERMINAL_RECORDING_ENABLED` | `false` | Record terminal sessions |
| `terminal.recording.required` | `APP_TERMINAL_RECORDING_REQUIRED` | `false` | Record every session, and refuse or close one that cannot be recorded |

With recording on, the terminal shows a notice that the session is recorded.

## What is recorded

Terminal output is recorded and stored encrypted. Typed input that the shell
echoes is part of the output, so it is recorded too. Hiding secrets is best
effort: do not rely on it to keep a secret out of a recording.

Commands run without a terminal are not recorded.

## Size limits and retention

| Setting | Default | What happens at the limit |
| --- | --- | --- |
| `terminal.recording.retention_days` | 30 | Older recordings are removed |
| `terminal.recording.max_session_mb` | 10 | The rest of the session is not kept and the recording is marked truncated |
| `terminal.recording.max_app_mb` | 500 | The app's oldest recordings are removed, with an audit entry |
| `terminal.recording.max_total_mb` | 5000 | The app using the most loses its oldest recordings first |

## Replay and delete

| Action | Who |
| --- | --- |
| List and replay an app's recordings | Admin of the app |
| List recordings across the server, delete a recording | Server admin |

Replays are written to the audit log.

In the dashboard, open the app's terminal tab and find **Terminal recordings**.

From the CLI:

```bash
levelrail-cli apps terminal-recordings list web
levelrail-cli apps terminal-recordings show web <id>
levelrail-cli apps terminal-recordings list-all
levelrail-cli apps terminal-recordings delete <id>
```

Opening recordings needs the control plane's master key.
