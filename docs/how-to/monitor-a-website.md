---
title: "How to monitor a website in Levelrail"
sidebarTitle: "Monitor a website"
description: "Turn on monitors, create an HTTP monitor for a site, send down alerts to a channel and read the check results with levelrail-cli."
---

After this guide Levelrail checks a website on an interval, sends you an alert when it goes down, and you have read its first results.

You need a running server, [`levelrail-cli`](/install-the-cli) signed in, and a [notification channel](/how-to/set-up-alerts) for the alerts.

## Turn monitors on

Monitors are off until you enable them on the server.

```bash
levelrail-cli settings runtime set monitors.enabled true
```

## Create an HTTP monitor

Pass the full URL. An `https://` target is created as an HTTP check.

```bash
levelrail-cli monitors create https://example.com/health --name "Example site"
```

For a check with more control, use the flags. This one expects 200 or 301, looks for a word in the body and checks every two minutes.

```bash
levelrail-cli monitors create --name "Example site" --kind http --url https://example.com/health --expect 200-299,301 --contains "ok" --interval 2m --timeout 5s
```

`--interval` sets how often the check runs. `--timeout` sets how long one check waits before it counts as failed.

## Send down alerts to a channel

A monitor alone does not notify you. Create a route that sends `monitor_down` alerts to a channel you already connected.

```bash
levelrail-cli alerts routes create --name monitors --channel CHANNEL_ID --kind monitor_down
```

Replace `CHANNEL_ID` with the id of your channel. Monitors that you add later are covered by the same route.

## Read the results

```bash
levelrail-cli monitors list
levelrail-cli monitors results MONITOR_ID --window 24h --limit 20
```

Replace `MONITOR_ID` with the id that `monitors list` printed. Each row is one check, so a run of failures shows the outage.

## Pause or remove a monitor

```bash
levelrail-cli monitors pause MONITOR_ID
levelrail-cli monitors resume MONITOR_ID
levelrail-cli monitors delete MONITOR_ID
```

Pause a monitor during planned maintenance so it does not send alerts. Delete it when the site is gone.

## Frequently asked questions

### Can I check a port instead of a web page?

Yes. Use `--kind tcp --host HOST --port PORT` for a plain port check, or `--kind tls --host HOST` to watch a certificate's expiry.

### Why did I get no alert?

Check that `monitors.enabled` is `true`, that the route exists with `alerts routes create`, and that `monitors results` shows failed checks for the monitor.
