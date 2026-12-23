---
title: "Fleet map and leadership view"
tag: "Beta"
description: See every project on every server, move apps and databases, watch private links, present dashboards and scrub back through the last day.
"og:url": "https://docs.levelrail.com/fleet-map"
---

One picture of what runs where, and whether it is healthy.

<Note>
The fleet map, leadership view and Servers view are part of the [Canvas](/canvas) beta: turn on `canvas` in Settings, Beta features. Server details need the root ability.
</Note>

| I want to | Go to |
| --- | --- |
| See every server and cloud | Fleet map, `/map` |
| Show someone the short version | Fleet map, **Leadership** |
| Move apps or databases | A project's canvas, **Servers** view |
| Put dashboards on a wall screen | Dashboard, **Present** |
| Look back a day | A project's map, clock button |
| Get the same facts in a terminal | `levelrail-cli fleet summary` |

## Fleet map

Open it from the command palette, the canvas dock or `/map`. Servers are grouped by cloud and region. Filter by project, hide empty servers, or press **What if it dies?** on a server for a dry run. Nothing on this map moves anything.

The `fleet_map` dashboard widget is a small version of it.

## Leadership view

Switch **Map** to **Leadership** for one screen in plain words:

- **Verdict:** healthy, or how many things need attention.
- **Three numbers:** what is running well, servers online, monthly cost. With no prices set it says so, not zero.
- **Risks to fix** and **Changed this week**.

## Project cards

Cards on the projects page show the cloud logos, the number of servers and, when prices are set, the cost for the last full month.

## Move, follow, cancel

In a project's **Servers** view, drag an item onto a server or press **Move**. Read the preview, then confirm.

- The card shows each step, with bytes copied and time left while data copies.
- **Cancel move** works until the new copy starts to take over. The app or database then runs on its original server again. Canceling a move that belongs to a drain also ends the drain.
- **Move history** lists recent moves.

```bash
levelrail-cli nodes moves cancel <move-id> --wait
```

**Several at once:** select items, press **Move together** and pick one target. Each is checked first. Databases move first, one at a time, and the first refusal or failure stops the rest. You can close the window, but leaving the Servers view stops the ones still waiting.

See [verified moves](/node-placement-and-moves#verified-moves).

## Private network lines

With the [mesh](/node-mesh) on, the **Servers** view draws a line between each pair of servers. Lines are hidden on phones, where the server cards list the links.

| Line | Meaning |
| --- | --- |
| Solid | Connected |
| Long dashes | Degraded |
| Short dashes | Down |
| Dots | Unknown |

The `mesh_link_down` [alert](/alerts) fires when a link stays down for `alerts.mesh_link_hold` (default 5 minutes).

## Fleet summary

```bash
levelrail-cli fleet summary
levelrail-cli fleet summary --json
```

It prints workloads and their health, servers by cloud and region, monthly cost, open risks and recent changes. You only see what you can read: servers and cost are left out without the root ability. The API is `GET /api/v1/fleet/summary`.

## Present mode

On the dashboard, press **Present**, choose the tabs and how often they change, then **Start presenting**. Arrow keys step through tabs and Escape leaves. Rotation is off when your system asks for reduced motion.

## Time scrubber

On a project's topology map, press the clock button and drag back up to 24 hours. Deploys and alerts land on the app cards as you go. **Live** returns to now. It only shows history and changes nothing.
