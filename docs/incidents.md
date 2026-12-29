---
title: "Incidents and postmortems"
description: Internal incidents opened from monitors and alerts, with notes, a draft public update, publishing to the status page and a structured postmortem.
"og:url": "https://docs.levelrail.com/incidents"
---

An internal incident tracks an outage from start to resolution. Incidents come from monitors and from alert rules. Nothing about an incident is public until you publish it. Publishing is the only way an incident reaches the [status page](/status-page).

Incidents need both `APP_MONITORS_ENABLED` and `APP_INCIDENTS_ENABLED` set to `true`. Without them, the incident API answers 501. The dashboard shows incidents on the Incidents page at `/incidents`.

## Lifecycle

An incident is `triggered`, then `acknowledged` when someone takes it, then `resolved`. Each step and each note is recorded on the incident timeline.

```sh
levelrail-cli incidents list --state triggered
levelrail-cli incidents show <id>
levelrail-cli incidents ack <id>
levelrail-cli incidents note <id> --body "Rolled back the migration"
levelrail-cli incidents resolve <id>
```

`list` and `show` need the `read:sensitive` ability because timelines carry probe detail. Acknowledging, noting and resolving need `write`, and every change is audited.

To open an incident by hand from a firing alert rule:

```sh
levelrail-cli incidents promote <alert-rule-id> --title "Checkout errors"
```

## Public update and publishing

A draft holds the public title, the first update text and optional status, impact and status page components. Nothing is shown until you publish.

```sh
levelrail-cli incidents draft <id> --title "Elevated errors" --body "We are investigating" --status investigating --impact major --components web,api
levelrail-cli incidents publish <id>
```

`--status` takes `investigating`, `identified`, `monitoring` or `resolved`. `--impact` takes `none`, `minor`, `major` or `critical`. `--components` takes status page component ids.

`publish` refuses an empty draft and sends the `updated_at` it fetched, so a draft that someone else changed in the meantime is not published unreviewed. To pin the version you reviewed, pass `--updated-at` with the value from `show`. There is no unpublish.

## Postmortems

A postmortem can be written only for a resolved incident. It has a summary, impact, root cause, resolution and action items.

```sh
levelrail-cli incidents postmortem draft <id>
levelrail-cli incidents postmortem edit <id> --summary "Pool exhausted" --root-cause "Pool size too low" --action-item "Raise pool to 50"
levelrail-cli incidents postmortem show <id>
levelrail-cli incidents postmortem publish <id>
```

`draft` fills the impact window and the list of alerts from the incident. `edit` changes only the flags you pass. `--action-item` can repeat and replaces the saved list. `publish` needs a summary and a root cause, and it locks the postmortem for good. Edits after publishing answer 409.

The limits come from `APP_INCIDENT_POSTMORTEM_FIELD_MAX` (default 8000 bytes per text field), `APP_INCIDENT_POSTMORTEM_ACTION_ITEMS_MAX` (default 50) and `APP_INCIDENT_POSTMORTEM_BODY_MAX`. These are also runtime settings under `incidents.postmortem_*`.

## Export an incident as a test case

```bash
levelrail-cli incidents case <id>
```

This prints a resolved incident as JSON to share or replay, with app, database, server, monitor, project and user names replaced by placeholders and without clock times. Read it before you share it, because free text can hold other details. The API is `GET /api/v1/incidents/{id}/case`.

## Open incidents from critical alerts

The runtime setting `incidents.from_critical_alerts` is off by default and applies live. When it is on, each critical alert rule that fires opens one internal incident per rule and resource. A silence or maintenance window stops it from opening. When the alert resolves, the incident gets an automatic note and is resolved. A rule that fires again soon after reopens the same incident.

`incidents.alert_max_per_hour` (default 10) bounds how many incidents alerts may open in an hour. `APP_INCIDENT_OPEN_MAX` caps open incidents.

## API

Routes under `/api/v1/incidents` include `GET` for list and show, `POST` to promote, `.../ack`, `.../resolve`, `.../notes`, `PUT .../draft`, `.../publish`, and `.../postmortem` for read, draft, save and publish. `GET /api/v1/status-page/incidents` returns published incidents only, for any caller. See the [API reference](/api-reference) for each route.

## More

- [Monitors](/monitors) covers the monitors that open incidents and the incident timing settings.
- [Alert rules and channels](/alert-rules-and-channels) covers the alert rules that can open incidents.
- [Status page](/status-page) covers the public page that published incidents appear on.
- [CLI reference: Incidents](/cli-reference#incidents) lists every flag.
