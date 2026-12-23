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

The dock holds shortcuts to Projects, Dashboards, Servers, Domains and your account. Dashboards opens your saved boards, including anything you saved from the Query page. Inside a project, the top bar has a project switcher and four tabs: Architecture, Observability, Logs and Settings. The switcher can be filtered by [project group](#project-groups). Observability, Logs and Settings each show their own panel for the project: pick one of its apps to see its metrics or log search, and Settings shows the team and links to each app's settings.

## The project wall

The Projects page in Canvas mode is a wall of project cards. You can:

- search by name,
- sort by name, newest or oldest,
- show a grid or a list,
- see how many apps are online, and when the last deploy ran.

Each card carries a small map of the project by level: edge, services and data. If you have no projects yet, the wall offers **New project** and **Start from a template**.

## Project groups

A group is a folder for apps and databases inside one project. Use groups to keep a large project readable. Deleting a group keeps what is inside it. Those apps and databases become ungrouped. You cannot delete a group while it holds members you cannot change: the answer is the same whether or not some of them are hidden from you, and never counts or names members.

Manage groups from the project card (**Manage groups**): add, rename, delete, and file each app or database into a group. A group filter then appears on the wall and in the project switcher, and the command palette lists **Projects in group** entries that open the wall filtered to that group. On the map, a group is drawn as a frame behind its members, with a header you can click to collapse it into one card.

From the CLI, use `levelrail-cli apps projects groups` in the [CLI reference](/cli-reference). The API is `GET` and `POST /api/v1/projects/{id}/groups`, `PATCH` and `DELETE /api/v1/projects/{id}/groups/{groupId}`, and a members call under it. Reads need the read ability, changes need write.

## The map and its modes

The Architecture tab of a project shows the map. A control on the map picks one of three modes:

| Mode | What it does |
| --- | --- |
| Edit | You can change the map: add, connect and remove. This is the default. |
| Locked | View only. |
| Wall | A full screen display for a screen on the wall. It shows how many items are healthy and names the failing ones, and has an **Exit wall** button (always visible on phones, quiet until you move the pointer on a desktop). Esc also exits. Leaving Wall returns you to your saved Edit or Locked mode. The screen is kept awake where the browser allows it. |

Edit and Locked are remembered in this browser. Wall is never remembered. Open it with `?map=wall`, and use `?map=locked` for a locked link. If your role cannot edit, the map is always Locked and Edit is not offered.

Add `?layers=data,domains,empty` to show exactly those layers (`data`, `domains`, `network`, `jobs`, `pipelines`, `hosts`) and, with `empty`, empty items; layers not listed are hidden and counted in the hidden chip, while services are always shown.

### Focus, then the sheet

Click an app, database or other card to focus it. The map zooms to it, dims the rest and lifts the card, and a small popover shows its summary with **Open** and, in Edit, **Remove**. **Open** (or pressing Enter on the card) opens the docked sheet. Esc steps back: first the sheet, then the focus, then the camera.

### Layers and empty items

The **Layers** menu turns Databases and volumes, Domains and certificates, Network and Hosts on or off. **Show empty** adds placeholders nobody runs yet, such as an app that was never deployed. Edit shows them by default and Locked hides them. **Show all** turns everything back on. Hidden items are counted next to the menu, as **N hidden**, and the count turns red and reads **N hidden, M failing** when a hidden item is failing.

### Badges, pop out and docked databases

Domains appear as small badges above the app they route to, with their certificate state. Open a badge for **Manage domains**, or **Pop out** to draw the domain as its own card and **Dock back** to return it. A database used by one app can sit docked under that app's card. It stays a database: click it to open its sheet. Zoomed far out, badges shrink to icons and text gives way to colored status blocks, so a large project stays readable.

### Groups on the map

A group frame has a chevron on its title. Press it, or press Enter with the chevron focused, to collapse the group into one card that shows its member count and status. Press the card to expand it again.

## Find, export and keyboard

- **Find.** Press `/` with the map focused (not in Wall mode) to open the find box. It matches app, database and other card names and kinds. Matches stay lit and the rest dim. Up and Down move between matches, Enter flies to the match and focuses its card, Esc closes the box.
- **Export.** The **Export** menu on the map saves the map as **SVG** or **PNG**, and copies or downloads the project topology as **Mermaid** or **DOT** text.
- **Keys.** With the map focused: arrow keys pan, `+` or `=` zooms in, `-` zooms out, `L` switches between Edit and Locked, `/` finds, and Esc steps back (sheet, then focus, then camera). `Alt+1` to `Alt+9` switch to the first nine saved views, and are ignored while a text field has focus. `v` outside a text field switches Dashboard and Canvas, see [Canvas and dashboard views](/canvas-and-dashboard-views).

## Start an empty map

An empty project's map offers three ways in:

- **First app steps.** Three steps: source (a starter, a Docker image or a public Git repo, with port and name), domain (optional, a generated name when an apps domain is set, otherwise the server's port URL) and deploy. You need permission to deploy to see it.
- **From a template.** Pick a catalog template and its services appear on the map as a preview. Nothing is deployed until you review and press **Deploy**.
- **Paste compose.** Paste a compose file, or drop a `.yml` or `.yaml` file, and the server parses it. Every service shows on the map before anything is created, and nothing is created until you press **Create**. A file larger than 256 KB by default is refused (a build setting, `VITE_COMPOSE_FILE_MAX_BYTES`).

## Deploy all preview

**Deploy all** (and the other run actions beside it) first asks the server for a plan without applying it. The map shows one chip per app that would change, and each chip lists what changes: the image (`image old to new`), environment keys (`+2 env`, `-1 env`, `~1 env`) and a port change (`port 8080`). If nothing would change it says so. Confirm to run it.

## Health timeline

The **Overview** tab of an app's sheet starts with a 24 hour strip of probe states (up, degraded, down, deploying, unknown). Next to it are the uptime percent and the incident count with minutes down, for example `99% up` and `1 incident, 12 min down in 24 h`. With no probe data it says so.

## Latency, errors and alerts on the map

- **Edge pills.** With the **Request latency** layer on (in the **Layers** menu), each edge that carries traffic shows a pill with `p50 ... ms / p95 ... ms` and, when requests fail, the error share (`4% err`). The numbers come from the service map. A pill reads **slow** past 500 ms p95 and **very slow** past 2000 ms. Those two limits and the error rate that colors the traffic rail (2 percent) are build settings: `VITE_CANVAS_LATENCY_WARN_MS`, `VITE_CANVAS_LATENCY_CRITICAL_MS` and `VITE_CANVAS_RAIL_ERROR_RATE`.
- **Alert badges.** An app or database with firing alerts shows a bell badge with the count. Click it to open the alert inbox filtered to that resource.
- **Group frames.** Alerts, status and the member count roll up to a collapsed group card, see Groups on the map above.

## The docked sheet

Click an app or database on the map to open its sheet. The sheet shows the same tabs as the classic page, and **Open in classic page** takes you there.

- Drag the edge to resize it. The width is remembered in this browser.
- **Pin sheet** keeps a sheet in the dock. You can pin up to 3, and the button says **Pin limit reached** after that.
- The open sheet is part of the address (`node` and `sheet`), so a refresh or a shared link reopens it.
- On narrow screens the sheet becomes a bottom sheet.

## Drafts are reviewed before apply

Edits on the map are a draft. New items are dashed and marked as not applied yet. Nothing reaches the server until you review the plan and press **Apply**, which uses [Platform as code](/platform-as-code). The full flow, including what it cannot do yet, is in [Canvas](/canvas).

Your draft is saved on the server with your own account preferences, one per project, so a refresh does not lose it and other users do not see it. It is size limited: by default 32 KB per draft and 50 projects with drafts. **Discard** removes it.

## Saved positions

When you drag a card on the map in Edit mode, Levelrail saves where you put it, per user and per project, for the Architecture view (`view=architecture`). Your layout follows you across browsers and is never shown to other users.

- **When it saves.** A short moment after you drop a card (600 ms by default), only the cards you moved are sent, in one request.
- **Reset layout.** The **Reset layout** button on the map deletes your saved positions, and the map lays itself out again.
- **First time.** If your browser already holds positions from before and the server has none, they are saved once. A layout already on the server is never overwritten by the browser copy.
- **Read-only accounts and agent tokens.** Moving cards is a write, so read-only accounts cannot save, and agent tokens and session links have no account of their own. The map keeps your positions in this browser only and shows one quiet notice.
- **Phone rows.** The wrapped rows on a phone are automatic. They are never saved, and they never replace your desktop layout.
- **What is stored.** Only cards you can see. A card you cannot see is not stored or returned.

The size caps are runtime settings, applied live and changeable under Settings, Security and runtime, in the Data retention card: `canvas.layout_max_bytes` (65536 bytes by default), `canvas.layout_max_nodes` (500 cards) and `canvas.layout_coord_bound` (100000, the largest distance from the origin on either axis). A save past the size caps answers HTTP 413, and a position past the bound answers HTTP 400. They are listed in [Runtime settings](/runtime-settings). The routes are `GET`, `PATCH` and `DELETE /api/v1/projects/{id}/canvas-layout`, documented in the [API reference](/api-reference). There is no CLI command for layouts.

### Saved views

A saved view is a named camera position plus the layers, map mode and usage layer you had on, so you can jump back to a setup such as "On call". Views are personal: each user has their own set per project, and nobody else sees them.

- **Use.** Open **Views** on the map toolbar. Type a name and press **Save view** to store the current camera, layers, map mode and usage layer. Click a view to switch to it, or press `Alt+1` to `Alt+9` for the first nine. Each row has rename and delete. Read-only users can list and switch views but see no save, rename or delete controls.
- **Who can save.** Listing needs read on the project. Saving, renaming and deleting need write, like the canvas draft, and each is recorded in the activity log. A project you cannot open answers 404.
- **Names.** 1 to 48 characters on one line, unique per project ignoring case.
- **Layers.** The ids are `data`, `domains`, `network`, `jobs`, `pipelines` and `hosts`. An unknown id answers HTTP 400.
- **Two tabs.** A create or rename may carry `base_hash` from the last list. If your views changed elsewhere in the meantime, the server answers HTTP 409 and nothing is saved.
- **Limits.** `canvas.views_max_per_project` (20 views, HTTP 409 past it), `canvas.views_max_bytes` (8192 bytes, HTTP 413), and `canvas.views_zoom_min_pct` and `canvas.views_zoom_max_pct` (15 and 250 percent). The camera position uses the existing `canvas.layout_coord_bound`. All apply live and are listed in [Runtime settings](/runtime-settings).
- **Routes.** `GET` and `POST /api/v1/projects/{id}/canvas-views`, and `PATCH` and `DELETE /api/v1/projects/{id}/canvas-views/{viewId}`, documented in the [API reference](/api-reference).
- **CLI.** `levelrail-cli projects canvas-views-list <project-id>` and `levelrail-cli projects canvas-views-delete <project-id> <view-id>`.

## On a phone

Phones in Canvas mode get a touch map on the Architecture tab. It opens in Locked mode, and the sheet opens as a bottom sheet. Dragging items to edit is a desktop gesture, and phone rows are not saved.

The map lays apps out in rows of two so text stays readable, and you pan to reach the rest. The toolbar sits in its own row below the map, with **Fit** in it, and the Layers button carries the hidden count instead of a separate chip. The project tab bar scrolls sideways and fades at the edge.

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
