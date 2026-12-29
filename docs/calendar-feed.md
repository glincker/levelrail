---
title: "Calendar feed"
description: "Subscribe any calendar app to your maintenance windows and certificate expiry dates with a private iCalendar link."
"og:url": "https://docs.levelrail.com/calendar-feed"
---

Put maintenance windows and certificate expiry dates in the calendar you already use. Levelrail gives you a private `.ics` link that any calendar app can subscribe to. It shows only what your account can see.

## Create the link

In the dashboard open **Alerts** and find the maintenance windows panel. From a terminal:

```bash
levelrail-cli calendar status
levelrail-cli calendar create
levelrail-cli calendar revoke
```

`create` prints the link once and replaces the earlier one.

## Keep it safe

The link is a secret: anyone who has it can read the feed. Revoke it if it leaks. You can manage it when signed in, or with an unrestricted API token of your own. A link created with a token stops working when that token is revoked or expires.
