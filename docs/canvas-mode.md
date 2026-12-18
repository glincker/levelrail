---
title: "Canvas mode"
tag: "Beta"
description: Use Levelrail through a project wall and a live map instead of the sidebar. How to turn it on, switch back to Classic, group apps, use the map modes and the docked sheet, and the Query page.
"og:url": "https://docs.levelrail.com/canvas-mode"
---

Canvas mode replaces the sidebar with a project wall, a live map of each project and a small dock for quick navigation. Classic mode is the sidebar layout you already know. You can switch between them at any time, and nothing about your projects changes.

<Warning>
**Beta**

Canvas mode is off by default. Until you turn it on, every page uses Classic mode.
</Warning>

## Turn it on

1. Open Settings, then Beta features.
2. Switch on **Canvas view** (the `canvas` feature). It applies at once, with no restart.
3. Use the switch at the bottom of the sidebar, **Switch to Canvas mode**. With the beta off, this switch leads to the Beta features page instead.

Accounts that have not chosen a mode also see a one-time card, **Try Canvas mode**, with **Try Canvas** and **Not now**. Either button is remembered, so the card does not come back.

You can also add `?shell=canvas` or `?shell=classic` to an address. A link wins over your saved choice. Your account choice follows you across browsers, with this browser as a fallback.

## Switch back to Classic

Use **Classic mode** in the dock, or the same switch labeled **Switch to Classic mode**. Turning the beta off also returns every page to Classic.

## The dock and the top bar

The dock holds shortcuts to Projects, Servers, Domains and your account. Inside a project, the top bar has a project switcher and four tabs: Architecture, Observability, Logs and Settings. The switcher can be filtered by [project group](#project-groups).

## The project wall

The Projects page in Canvas mode is a wall of project cards. You can:

- search by name,
- sort by name, newest or oldest,
- show a grid or a list,
- see how many apps are online, and when the last deploy ran.

Each card carries a small map of the project by level: edge, services and data. If you have no projects yet, the wall says so and points you to create one.

## Project groups

A group is a folder for apps and databases inside one project. Use groups to keep a large project readable. Deleting a group keeps what is inside it. Those apps and databases become ungrouped.

Manage groups from the project card (**Manage groups**): add, rename, delete, and file each app or database into a group. A group filter then appears on the wall and in the project switcher. On the map, a group is drawn as a frame behind its members, with a header you can click to collapse it into one card.

From the CLI, use `levelrail-cli apps projects groups` in the [CLI reference](/cli-reference). The API is `GET` and `POST /api/v1/projects/{id}/groups`, `PATCH` and `DELETE /api/v1/projects/{id}/groups/{groupId}`, and a members call under it. Reads need the read ability, changes need write.

## The map and its modes

The Architecture tab of a project shows the map. A control on the map picks one of three modes:

| Mode | What it does |
| --- | --- |
| Edit | You can change the map: add, connect and remove. This is the default. |
| Locked | View only. |
| Wall | A full screen display for a screen on the wall. It shows how many items are healthy and names the failing ones, and has an **Exit wall** button. The screen is kept awake where the browser allows it. |

Edit and Locked are remembered in this browser. Wall is never remembered. Open it with `?map=wall`, and use `?map=locked` for a locked link. If your role cannot edit, the map is always Locked and Edit is not offered.

## The docked sheet

Click an app or database on the map to open its sheet. The sheet shows the same tabs as the classic page, and **Open in classic page** takes you there.

- Drag the edge to resize it. The width is remembered in this browser.
- **Pin sheet** keeps a sheet in the dock. You can pin up to 3, and the button says **Pin limit reached** after that.
- The open sheet is part of the address (`node` and `sheet`), so a refresh or a shared link reopens it.
- On narrow screens the sheet becomes a bottom sheet.

## Drafts are reviewed before apply

Edits on the map are a draft. New items are dashed and marked as not applied yet. Nothing reaches the server until you review the plan and press **Apply**, which uses [Platform as code](/platform-as-code). The full flow, including what it cannot do yet, is in [Canvas](/canvas).

Your draft is saved on the server with your own account preferences, one per project, so a refresh does not lose it and other users do not see it. It is size limited: by default 32 KB per draft and 50 projects with drafts. **Discard** removes it.

## On a phone

Phones in Canvas mode get a touch map on the Architecture tab. It opens in Locked mode, and the sheet opens as a bottom sheet. Dragging items to edit is a desktop gesture.

## Query

The Query page searches across every app from one place. Open it from the navigation or the command palette. Pick a source:

| Source | Needs | Filters |
| --- | --- | --- |
| Logs | nothing | search text, minimum level (warnings or errors), time range |
| Access | an app | search text, status, time range |
| DNS | nothing | app, name, result code, time range |
| Metrics | an app | CPU, memory, network in or out, time range |
| Traces | an app | time range |
| Changes | an app | none |

Time range is the last 15 minutes, hour or 24 hours. Press **Run query** to search. Log search text uses the [log search syntax](/log-search-syntax). If the DNS query log or tracing is off, the page says so and offers to turn it on, subject to your permissions.

Metrics and changes results have **Add to dashboard**, which collects blocks in a tray. Reorder them, then **Save dashboard** into a new or existing dashboard. You can also save and delete named queries.
