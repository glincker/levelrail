---
title: "On-call schedules"
sidebarTitle: "On-call"
description: "Rotate who is paged, escalate unacknowledged alerts, and check that a page will reach someone."
"og:url": "https://docs.levelrail.com/on-call"
---

A schedule rotates through its members at the handoff time. When an alert fires and nobody acknowledges it in the Inbox, the schedule's steps run in order: notify the person on call, the next person, or a named [channel](/alert-rules-and-channels#notification-channels). A step that fails to send is tried again at the next check and does not stop later steps.

## Create a schedule

Use the On-call page, or the CLI:

```bash
levelrail-cli oncall schedules create --name Payments --members ann:CHANNEL_ID,bob:CHANNEL_ID --steps 0:oncall,15:next
levelrail-cli oncall now
```

## Will a page reach someone?

Each enabled schedule shows a verdict: a page **reaches someone**, reaches someone **late** (the first step fails and a later one works) or reaches **nobody**. The check splits the coming days at every handoff and override and lists the times with a problem:

- the person is not in the user list
- a step has no channel, or its channel is deleted or disabled
- the last deliveries of a channel all failed (a warning, see the `alerts.channel_fail_streak` setting)
- the rotation is empty, the schedule has no steps, or a "next" step has only one person

The check only reads. It never sends a message. It looks 28 days ahead by default (the `oncall.check_days` setting).

```bash
levelrail-cli oncall check                       # exits 1 if at some time nobody is reached
levelrail-cli oncall check --schedule Payments --days 14
```

## Cover a gap

On the dashboard, press **Cover** beside the time span and pick a person. From the CLI:

```bash
levelrail-cli oncall cover Payments --user ann --dry-run   # show the plan
levelrail-cli oncall cover Payments --user ann --yes       # cover the first unreachable time
levelrail-cli oncall cover Payments --user ann --from 2026-05-04T09:00:00Z --for 8h --yes
```

Covering adds an override. It does not change the rotation.
