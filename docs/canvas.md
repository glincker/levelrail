---
title: "Canvas"
tag: "Beta"
description: "Beta visual editor for a project: add apps and databases, connect them, review every change as a plan, then apply it. What it can and cannot do."
"og:url": "https://docs.levelrail.com/canvas"
---

Canvas is a beta editor on top of the [project topology graph](/service-topology-graph). You add, connect and remove things, and see every change as a reviewable plan before anything is saved. Nothing reaches the server until you press **Apply**.

<Warning>
**Beta**

Canvas is off by default. Turn it on in Settings, Beta features (the `canvas` switch). It applies at once, with no restart. Review and Apply also need [Platform as code](/platform-as-code) (`iac`, on by default) switched on, because the plan and the apply are its API. If `iac` is off, Canvas says so and links to the switch.
</Warning>

## Open it

With the beta on, a project's page shows a **Canvas** button next to **Topology**. It opens `/projects/<id>/canvas`, which now shows the project page in its canvas view. See [Canvas and dashboard views](/canvas-and-dashboard-views) for the switch. With the beta off the button is not drawn, the route redirects to Beta features, and no extra data is requested on any other page.

## What you can do

| Edit | How it is applied |
| --- | --- |
| Add an app | A new app that runs a prebuilt image (name, image, port). Planned and applied as an `App` document in this project. |
| Add a database | Postgres, Redis or MySQL, with an optional version. Planned and applied as a `Database` document in this project. |
| Add from a template | Pick a catalog template. It joins the draft as an app and installs when you apply. |
| Wire an app to another app | Sets a variable on the first app to the internal URL of the second. |
| Route a domain to an app | Adds a hostname, or moves one from another app. |
| Restart or redeploy a live app | Queued in the draft and run when you apply. |
| Remove an app or database | Queued in the draft. You type the name to confirm, data volumes are kept, and the item can be restored from Recently deleted. |
| Connect an app to a database | Applied through the app connections API after the plan is applied. The environment variable name is optional; blank lets the server pick one. |
| Remove a connection | Removes the connection that the connections API holds for that app and database. |

New nodes are drawn with a dashed border and the label "Draft, not applied yet". Pan, zoom, drag and the keyboard controls of the topology page work the same here. Boxes outside the visible area are not drawn, so a large project stays responsive.

## Drag to add and connect

The palette above the canvas holds App, Postgres, Redis and MySQL. Drag one onto the canvas, or click it, to open its form with the name and engine already filled in. A dragged item lands where you drop it.

To connect, drag the handle on the right edge of an app onto a database. The connection joins the draft with no variable name set, so the server picks one. To choose the name, use the **Connect an app to a database** form beside the canvas.

## Pending changes

A bar at the bottom of the page counts the changes in the draft. **Details** lists them and removes them one at a time, **Discard** drops them all, and **Review changes** opens the plan.

## On a phone

Narrow screens show a list instead of the canvas, grouped by kind. Expand a row for its status, actions and links, and remove connections there. Click a palette item to add it; dragging is a desktop gesture.

## Review and apply

**Review changes** builds a plan from the draft with the same plan endpoint as **Settings, Infrastructure as code** (`POST /api/v1/apply/plan`) and shows it with the same diff view: created, changed and removed items, with field-level changes.

- If the server rejects the draft, the file, line and reason are shown in the dialog, with the next step. Go back, fix or remove the named item, and review again.
- **Apply** is disabled while the plan has error items or while there is nothing to change.
- Apply sends the reviewed plan hash (`POST /api/v1/apply`), so it only proceeds if live state still matches what you reviewed. If it changed, review again.
- Connection changes are not part of the server's plan, so they are listed separately and marked as not previewed. They run after the plan applies, in order, and stop at the first failure. Anything after a failed step is reported as skipped.

If an apply partly succeeds, the dialog says which items applied and which did not. The draft stays in the page so you can retry.

## Drafts are saved

Your draft is saved on the server with your account, one per project, so a reload or another browser does not lose it and other users do not see it. A copy also stays in the browser in case a save fails. If the draft changed somewhere else, Canvas says so and shows the latest version. **Discard** removes it. The size limits are in [Canvas mode](/canvas-mode#drafts-are-reviewed-before-apply).

## Servers view

The switch on the canvas has two views, **Map** and **Servers**. Servers draws this project's apps and databases on the machines that run them, grouped by cloud and region.

- Each server card shows health, CPU type, capacity, mesh links to other servers, and a count of items from other projects.
- **What if it dies?** is a dry run that lists what could move elsewhere and what could not. Nothing is moved.
- To move something, drag it onto another server, or press **Move**. While you drag, each server says whether it can take it. Dropping opens a dialog with a preview: how the data and image get there, whether it goes offline, and why the move would be refused. Nothing starts until you confirm, and progress shows on the card.

A move is not part of the draft: it starts as soon as you confirm it. Moving needs the root ability, and a locked map does not offer it. See [verified moves](/node-placement-and-moves#verified-moves) and [CPU types](/multi-node#cpu-types).

## What it cannot do yet

- **Pulling in an existing app from another project.** It is not part of the draft.
- **Volumes.** Linking a shared volume has no plan or apply path (platform as code rejects volumes), so it is not editable here.
- **Load balancers, dependencies and egress rules.** They show on the graph. Change them from the app.
- **Editing an existing app or database.** Change its image, port or settings on its own page.
- **Bindings declared in `app.yaml`.** A database reached through an `env: { from: ... }` binding or an app.yaml attachment is not a connection Canvas owns. Removing one is reported and left alone.
- **Git-built apps.** Platform as code manages image apps only.

## Evidence

Beta. Unit tests cover the draft-to-plan mapping, the connection step runner and the toggle gating, and component tests cover the review dialog states. There is no end-to-end test and it has not been run against a real instance yet. See [feature status](/feature-status).

## See also

- [Fleet map and leadership view](/fleet-map) - every project on every server
- [Project topology graph](/service-topology-graph) - the read-only view Canvas builds on
- [Platform as code](/platform-as-code) - the plan and apply path, and its limits
- [Connecting apps to databases](/connecting-apps-to-databases) - the connections Canvas creates and removes
- [Experimental features](/experimental-features) - how the beta switches work
