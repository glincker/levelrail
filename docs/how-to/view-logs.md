---
title: "How to view and search app logs in Levelrail"
sidebarTitle: "View logs"
description: "Open an app's logs in Levelrail, search them by text or time window, and follow a live tail from the dashboard or with the CLI."
---

After this guide you can read an app's recent output, filter it to the lines you need and follow new lines as they arrive.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the app's Logs tab">
Open the app and choose the **Logs** tab. It opens on the **Live** view, which shows recent lines and then new ones as they arrive.

<Frame>
  <img src="/assets/screenshots/logs-light.png" alt="Levelrail Logs tab showing the Live view with line filter and level filters" className="block dark:hidden" />
  <img src="/assets/screenshots/logs.png" alt="Levelrail Logs tab showing the Live view with line filter and level filters" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Search for the text you need">
Type in **Filter lines** to narrow the live view. To search stored logs, open **Search** and type a word such as `error`.
</Step>
<Step title="Pause the live view">
Use the pause button above the log to hold the list still while you read.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps logs web --since 30m --tail 100
levelrail-cli apps logs web --since 30m --q error
levelrail-cli apps logs web --follow
levelrail-cli apps logs web --from 2026-11-19T22:00:00Z --until 2026-11-19T23:00:00Z --file web-errors.log
```

`--follow` keeps the stream open until you stop it. `--file` writes the entries to a new file and never overwrites one.
</Tab>
</Tabs>

## Frequently asked questions

### Why are my logs empty?

The app may not have written anything in the window. Widen `--since` first and try again.

### How do I see the logs around a past incident?

Use `--from` and `--until` with the time window, for example `levelrail-cli apps logs web --from 2026-11-19T22:00:00Z --until 2026-11-19T23:00:00Z`. On the Metrics tab you can also click a chart and choose **View logs at this time**.

### Can I send logs to another system?

Yes. Configure a log drain for the app. See [Log drain fields](/log-drain-fields) for the settings.

## Related

- [Observability](/observability) covers metrics, traces and the log explorer.
- [Debug an app with logs and metrics](/tutorials/debug-an-app-with-logs-and-metrics) walks through a real investigation.
