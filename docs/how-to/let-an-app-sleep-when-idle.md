---
title: "How to let an app sleep when idle in Levelrail"
sidebarTitle: "Let an app sleep when idle"
description: "Turn on sleep when idle for a Levelrail app so it stops after a quiet period and uses no memory or CPU, then wakes on the next request."
---

After this guide an idle app stops after the quiet period you chose and wakes again on its next request.

You need a deployed app with a domain, so a request can wake it.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the app's Resources tab">
Open the app and choose the **Resources** tab. The **Sleep when idle** card is on this tab.
</Step>
<Step title="Turn on sleep when idle">
Choose **Turn on sleep when idle**. Under **Sleep after idle for**, pick a time. Starting with 30 minutes is a safe choice.
</Step>
<Step title="Check the state in the apps list">
A sleeping app shows an **Asleep** badge in the apps list.
</Step>
<Step title="Wake the app when you need it">
Choose **Wake now** on the Resources tab, or just send a request to the app's domain. Opening the app in the dashboard does not wake it.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps sleep enable web --after 30m
levelrail-cli apps sleep status web
levelrail-cli apps sleep disable web
```

`disable` turns sleep off and wakes the app first.
</Tab>
</Tabs>

## Frequently asked questions

### Does sleeping delete anything?

No. Settings, domains, secrets and volumes stay. Sleeping stops the containers the same way **Stop** does.

### Why will sleep not turn on?

The Sleep when idle card and `apps sleep status` list what blocks it, together with the fix.

### Can cached pages load while the app sleeps?

Yes, if response caching is on for the domain. Cached pages answer without waking the app. See [Sleep when idle](/sleep-when-idle) for the rules.

## Related

- [Sleep when idle](/sleep-when-idle) covers wake times, stacks of services and what blocks sleep.
- [Resource advisor](/resource-advisor) helps size the limits of apps that stay awake.
