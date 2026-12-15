---
title: "Canvas and dashboard views"
description: Switch a project page or the topology page between the dashboard and the canvas at any time. The choice follows your account, and a link can carry it.
"og:url": "https://docs.levelrail.com/canvas-and-dashboard-views"
---

Project pages and the project topology page can show the same data two ways: as a **Dashboard** (cards and lists) or as a **Canvas** (a graph you can wire up). Neither is the default for everyone. You choose, and you can change your mind at any time.

## Turn it on

Settings, Beta features, **Canvas view available**. Once it is on, a **Dashboard | Canvas** switch appears in the header of the project page and the topology page. With it off, every page shows the dashboard (the topology page keeps its graph) and any saved canvas choice is ignored.

## Switch

- Click the switch, or press `v` outside a text field.
- Command palette: **See in canvas mode** and **See in dashboard mode**.
- Links: add `?view=canvas` or `?view=dashboard`. A link wins over your saved choice, and switching rewrites the address without adding a history entry.

On a phone the switch is hidden and the dashboard list is shown.

## What is remembered

The order of precedence is the link, then your account, then this browser, then the default (dashboard for a project, canvas for topology). Your account copy follows you across browsers; the browser copy is a fallback when the server cannot store it.

From the CLI:

```sh
levelrail-cli auth ui view-mode get
levelrail-cli auth ui view-mode set project canvas
levelrail-cli auth ui view-mode reset
```

The API is `GET`, `PUT` and `DELETE /api/v1/me/preferences/view-mode`; `PUT` takes `{"surface":"project|infra","mode":"dashboard|canvas"}`.

## Same actions in both views

Pause, restart, clone, export and delete are in the header of both views, and both read the same project data. Editing the graph as a reviewable plan stays in the canvas; see [Canvas](/canvas).
