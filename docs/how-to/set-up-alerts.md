---
title: "How to set up alerts in Levelrail"
sidebarTitle: "Set up alerts"
description: "Connect a notification channel, send a test message and create an alert rule for an app in Levelrail. Dashboard and CLI steps with examples."
---

After this guide an app sends you a notification when a rule fires, and you have checked that the channel delivers.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Connect a notification channel">
Open **Settings, Notification channels** and choose **Connect channel**. Pick the kind, for example ntfy, fill in its fields and connect.
</Step>
<Step title="Open the app's Alerts tab">
Open the app and go to **Alerts**. The tab lists its rules.
</Step>
<Step title="Create an alert rule">
Choose **Create rule**. Pick a kind, fill the fields it needs, such as the metric, comparator and threshold, attach the channel and save.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli channels create --name ntfy-alerts --kind ntfy --notify-url "https://ntfy.example.com/levelrail-alerts?auth=TOKEN"
levelrail-cli channels test CHANNEL_ID
levelrail-cli apps alerts create web --name "High CPU" --kind threshold --metric cpu_percent --comparator ">" --threshold 90 --for-duration 5m --channel-id CHANNEL_ID --severity warning
levelrail-cli apps alerts list web
```

`channels test` sends a real message, so check your phone or inbox right away. Replace `CHANNEL_ID` with the id that `channels create` printed.
</Tab>
</Tabs>

## Frequently asked questions

### Which alert kinds can I use?

Threshold rules compare a metric against a number. Crashloop rules fire when a container restarts too often. Run `levelrail-cli apps alerts create -h` for every kind and flag.

### Do I need to write rules for every app?

No. Levelrail ships default alerts. Review them under **Alerts, Defaults**, or run `levelrail-cli alerts defaults list`, and turn off the ones you do not want.

### Where do fired alerts show up?

In **Alerts** in the sidebar. See [Alert inbox](/alert-inbox) for the workflow.

<Frame>
  <img src="/assets/screenshots/alerts-light.png" alt="Levelrail Alerts inbox listing fired and resolved alerts" className="block dark:hidden" />
  <img src="/assets/screenshots/alerts.png" alt="Levelrail Alerts inbox listing fired and resolved alerts" className="hidden dark:block" />
</Frame>

## Related

- [Alert rules and channels](/alert-rules-and-channels) lists every kind and channel type.
- [Send alerts to ntfy](/tutorials/alerts-to-ntfy) is a full walkthrough with quiet hours.
