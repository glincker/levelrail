---
title: "Sandboxes (Beta)"
description: "Connect an InstaBox account and run short-lived boxes that delete themselves."
---

**Beta.** Commands, fields and limits can still change.

A sandbox box is a short-lived virtual machine at [InstaBox](https://instabox.sh). Use one to try a command or preview a port without touching your own servers. InstaBox bills you for the boxes.

## Connect an account

```bash
levelrail-cli sandbox account add --name Main --key-file instabox.key
levelrail-cli sandbox account list
levelrail-cli sandbox account remove <account-id>
```

`account list` also shows each account's plan, box limits, usage and billing link, read from InstaBox. The API route is `GET /api/v1/sandbox/accounts/{id}/plan`.

Without `--key-file` the CLI asks for the key, or reads it from standard input. The key is checked first, then stored encrypted. It is never returned, logged or put in an error message.

## Work with boxes

```bash
levelrail-cli sandbox template list <account-id>
levelrail-cli sandbox box create <account-id> --name try --template agent-browser --ttl 900
levelrail-cli sandbox box list <account-id>
levelrail-cli sandbox box exec <account-id> <box-id> "uname -a"
levelrail-cli sandbox box expose <account-id> <box-id> 8080
levelrail-cli sandbox box unexpose <account-id> <box-id> 8080
levelrail-cli sandbox box pause <account-id> <box-id>
levelrail-cli sandbox box resume <account-id> <box-id>
levelrail-cli sandbox box logs <account-id> <box-id> --tail 200
levelrail-cli sandbox box delete <account-id> <box-id>
```

`exec` exits with the command's own exit code, or 124 when the command timed out.

To run one command in a fresh box:

```bash
levelrail-cli sandbox box run <account-id> "uname -a" --template agent-browser --ttl 900
```

`run` creates a box, waits until it is running, runs the command, deletes the box and exits with the command's code. The box is also deleted when the command fails or you interrupt. Pass `--keep` to leave it running.

A paused box shows the state `paused`. It keeps its memory and still counts toward the box limit and its delete time.

## Snapshots and forks

```bash
levelrail-cli sandbox snapshot save <account-id> <box-id> dev-base
levelrail-cli sandbox snapshot list <account-id>
levelrail-cli sandbox box create <account-id> --snapshot <snapshot-id>
levelrail-cli sandbox box fork <account-id> <box-id> --name try --ttl 900
levelrail-cli sandbox snapshot delete <account-id> <snapshot-id> --confirm <snapshot-id>
```

Both copy a box's disks, not its memory or running programs. A snapshot of a running box starts as `pending` and becomes `ready` when InstaBox has uploaded it. InstaBox refuses to save or fork a paused box, so resume it first. A fork counts toward the box limit and gets its own delete time. InstaBox may refuse a fork when the box's host has no room: save a snapshot and create from it instead. Your plan limits how many snapshots you can keep.

## Templates and the free plan

`template list` marks what your plan can use. InstaBox's free plan allows one box, and creates from `agent-browser` (the default), `android`, `omarchy`, `t3os` or `hermes`. The `ci` template is only for GitHub jobs and is not offered. A free account may need a card on file before its first box; the card is not charged.

| Route (under `/api/v1/sandbox/accounts/{id}`) | What it does |
| --- | --- |
| `GET /templates` | Templates, each with `available` and `reason` |
| `DELETE /boxes/{box}/ports/{port}` | Stop publishing a port |
| `POST /boxes` with `template_id` | Create from `id` or `id@version` |
| `POST /boxes/{box}/pause`, `/resume` | Pause and resume |
| `GET /boxes/{box}/logs?tail=N` | Console tail (1 to 5000 lines) and recent operations |
| `POST /boxes/{box}/fork` | Copy into a new box (`name`, `ttl_seconds`) |
| `POST /boxes/{box}/snapshots` with `name` | Save a snapshot |
| `GET /snapshots`, `DELETE /snapshots/{snapshot}?confirm=ID` | List and delete snapshots |
| `POST /boxes` with `snapshot_id` (`?confirm=ID` unless the source box is ours) | Create from a snapshot |

## When InstaBox refuses

The API answer carries InstaBox's `code`: `card_required` and `early_allowance_ended` (402), `template_not_allowed` (400), `operation_conflict`, `fork_unavailable` and `quota_exceeded` (409), `rate_limited` and `concurrency_limit` (429, with `Retry-After` when InstaBox sends it).

## Limits and safety

- Every box created here is deleted automatically. The lifetime is 60 seconds to 24 hours.
- A port is private unless you pass `--public`.
- A box that was not created here needs `--confirm <box-id>` before a command, a port, a pause, a resume, its logs, a snapshot, a fork or a delete. Deleting a snapshot always needs `--confirm <snapshot-id>`. Creating a box from a snapshot needs it too when the source box is gone or was not created here. MCP tools never send it.
- App environment variables and secrets are never sent to a box. Do not type them into a command.
- Every route needs the root ability, and changes are written to the audit log.

| Runtime setting | Default | What it limits |
| --- | --- | --- |
| `instabox.default_ttl_secs` | 3600 | Lifetime of a box when none is given |
| `instabox.max_boxes` | 3 | Boxes created here that can run at once, per account. Your InstaBox plan can allow fewer |
| `instabox.calls_per_minute` | 60 | Calls to InstaBox, per account |
| `instabox.max_concurrent_execs` | 4 | Commands running at once, per account |
| `instabox.snapshot_prompt_secs` | 600 | Time before deletion at which the dashboard offers a snapshot, in seconds |

## Not yet available

There are no MCP tools for sandbox boxes yet. Use the CLI, the dashboard or the API.
