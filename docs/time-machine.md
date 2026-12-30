---
title: Time machine
description: See every version of your server, what changed between two moments and who did it, then put one resource or everything back after showing the plan.
"og:url": "https://docs.levelrail.com/time-machine"
---

The time machine keeps a history of how your server is set up. After a change, it waits for things to settle and records a point: which resources exist and how they are configured, and who made the change. A point is only stored when something is different.

You need a root token or an admin account.

## What is recorded

The same resource documents that [export](/platform-as-code) writes: apps, databases and the other resources you can describe as files.

## What is not recorded

- Env values. A point holds the names of variables, never their values.
- Data. Database contents, volumes and uploaded files are not in a point.
- Users.
- Status page components, external apps, on-call schedules, alert silences, outgoing event webhooks and ingress firewall rules.

A point carries a warning for anything it could not read. Such a resource is never shown as removed.

## See what changed

Open **Time machine** in the dashboard, or use the CLI:

```
levelrail-cli time-machine list
levelrail-cli time-machine list --resource web
levelrail-cli time-machine diff 42
levelrail-cli time-machine diff 40 --to 42
```

Wherever a point id goes, `--at` works instead. It takes a local time or how long ago: `--at "2026-12-29 14:00"` or `--at 2h`.

## Go back

```
levelrail-cli time-machine restore 42 --plan
levelrail-cli time-machine restore 42 --only App/web
levelrail-cli time-machine restore --at 2h
```

A restore shows the plan first and asks before it writes. In a script, pass `--yes`.

- Nothing is deleted. What was created since then is listed and left alone.
- Domains, volumes, labels and tags added to an app since then are kept and shown as keep. Everything else on the resource is put back.
- Env values are not changed. A variable that existed then and is missing now is named, so you can set it again.
- An app or database deleted within the [undo window](/deploying-apps-operate#delete-and-clean-up) is first brought back by the undo, with its variables and data, then the saved settings are applied. The plan says so. It comes back stopped.
- After the undo window, a deleted app or database comes back as a definition only. Restore its data from a [backup](/database-backup-and-restore).
- If the server changed between the plan and the restore, nothing is written. Run it again.
- A point is recorded before every restore, and the output shows the command that goes back to it. Resources a restore created stay, delete them yourself if you do not want them.

Restore follows the same rules as [apply](/platform-as-code): it is refused while apply is switched off, during an emergency lock, or for resources that a stack owns.

## Keep a point

```
levelrail-cli time-machine save --label "before the upgrade"
levelrail-cli time-machine pin 42
```

Pinned points are never removed by the clean-up, and neither is the newest one.

## Settings

Set these under Settings, Runtime settings.

| Setting | Default | Meaning |
| --- | --- | --- |
| `time_machine.enabled` | on | Record points. |
| `time_machine.settle_seconds` | 60 | Quiet time after a change before the point is taken. |
| `time_machine.keep_days` | 90 | Unpinned points older than this are removed. |
| `time_machine.keep_max` | 500 | Most points kept. |

## How it differs from backups and rollback

- [Time travel](/time-travel) covers one app's settings. The time machine covers the whole server.
- A backup holds data. The time machine holds configuration. To get rows or files back, use a backup.
- [Rollback](/rollback) puts one app back on an earlier build. The time machine covers the whole server's configuration and shows who changed it.
- The [audit log](/audit-log) lists requests. The time machine shows their effect and can reverse it.
