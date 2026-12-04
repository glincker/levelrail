---
title: "Update center"
description: "Every pending update in one read only list, with risk and how to undo it."
---

# Update center

One read only list of pending updates. It applies nothing. Use the CLI or `GET /api/v1/update-center`; there is no dashboard page yet.

```bash
levelrail-cli updates pending
levelrail-cli updates pending --json
```

## Classes and access

| Class | Source | Who sees it |
| --- | --- | --- |
| platform | the cached release lookup | read, instance wide members |
| agents | node version skew | root |
| os | stored OS patch readings | root |
| databases | upgrade advice for databases you can read | read |
| images | the last image update check of apps you can read | read |
| templates | catalog plans for template apps you can read | read |

Agents without production reach do not see production apps in the images class.

## Status

A class is `pending`, `up_to_date`, `unknown`, `none` (nothing to check) or `no_access`. Anything never checked, unreadable or not cached counts as unknown, never as up to date. The request makes no registry or release lookups.

## Undo

| Kind | Meaning |
| --- | --- |
| `restore_point` | Platform restore points exist (shown to root). Confirm one covers your version. |
| `backup` | A database upgrade takes a backup first. Restoring loses later writes. |
| `redeploy_previous` | The previous image or compose can be redeployed. Volume data is not restored. |
| `none` | There is no way back from here. |
| `unknown` | Your access does not show it. |
