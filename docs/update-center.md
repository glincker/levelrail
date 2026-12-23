---
title: "Update center"
description: "Every pending update in one list, with versions, risk, backup and how to undo it."
---

# Update center

One list of pending updates. Use the dashboard page, the CLI or `GET /api/v1/update-center`. The API and CLI only read.

## Dashboard

Open the Servers page and pick the Updates tab, or search for "Update center" in the command palette. The page is at `/update-center`. It shows each class with its status, pending, unknown and checked counts, and a link to the source page. Each pending item shows its versions, risk, whether a backup exists and how to undo it.

With deploy access you can apply an app image update (after a confirmation) or a template upgrade (after reviewing the plan) from the page. These use the same routes, permission checks and audit entries as the app page. Every other class links to its preview. `updates pending` prints the matching command under each item. The class and risk filters are kept in the URL, so a filtered view can be shared. A risk filter shows only matching pending items, so an empty result does not mean everything is up to date. Notes and item details come from the API and are in English.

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

A class is `pending`, `up_to_date`, `unknown`, `none` (nothing to check) or `no_access`. Anything never checked, unreadable or not cached counts as unknown, never as up to date. The request makes no registry or release lookups. A release lookup older than an hour, or expired, never reads as up to date.

Members of non default teams only get app images; the other classes show `no_access`, like their source routes. `checked_at` is the oldest reading behind a class: the release lookup, agent last contact, OS patch reading or image check. Databases and templates are computed on request and have none.

## Undo

| Kind | Meaning |
| --- | --- |
| `restore_point` | Platform restore points exist (shown to root). Confirm one covers your version. |
| `backup` | A database upgrade takes a backup first. Restoring loses later writes. |
| `redeploy_previous` | The previous image or compose can be redeployed. Volume data is not restored. |
| `none` | There is no way back from here. |
| `unknown` | Your access does not show it. |
