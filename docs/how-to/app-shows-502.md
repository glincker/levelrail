---
title: "How to fix a 502 Bad Gateway on your app in Levelrail"
sidebarTitle: "App shows 502"
description: "Find why the proxy in front of your app cannot reach it, then check the app is running, listening on the right port and passing its health check."
---

A `502 Bad Gateway` page means the proxy in front of your app reached Levelrail, but could not get an answer from the app behind it. The app may be stopped, crashing, listening on another port, or failing its health check. The steps below go from the quickest check to the deepest one.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Check the app status">
Open the app. If the status is stopped, crashing or unhealthy, the 502 is coming from the app itself. Go to the next step.
</Step>
<Step title="Read the recent errors">
Open **Logs** and filter to errors for the last hour. A crash loop, a missing environment variable or a port error shows here first.
</Step>
<Step title="Check the deploy">
Open **Deploys**. If the newest deploy failed or never became healthy, read its failure and suggested fix. The previous version may still be serving, or it may be gone.
</Step>
<Step title="Restart once the cause is fixed">
Restart the app from the app page after you change the setting or the code. Then load the site again.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps get web
levelrail-cli apps logs web --since 1h --level error
levelrail-cli apps listening-ports web
levelrail-cli apps diagnose web
levelrail-cli apps restart web
```

`apps get web` shows the state and the configured port. `apps logs web --since 1h --level error` shows only recent errors. `apps listening-ports web` lists the ports the app really listens on. `apps diagnose web` explains a crash loop or failed deploy in one report. `apps restart web` starts the app again once the cause is fixed.
</Tab>
</Tabs>

## Match the port

The proxy sends traffic to the port the app is configured to serve. If the app listens on a different port, or only on `127.0.0.1` inside its container, every request returns 502 even though the app is running.

Compare the two outputs: the configured port from `apps get web` must appear in `apps listening-ports web`. If it does not, change the app's port setting or the port your app listens on, then restart it. The app must listen on all interfaces inside the container, not only on loopback.

## Check the health check

A readiness check that keeps failing keeps the new version out of service, so the proxy has nothing healthy to send traffic to. Open the deploy and read the health check result. If the check path returns an error code or takes too long, fix the path or the startup time before you deploy again.

## When the proxy is in front of Levelrail

If a Cloudflare tunnel, a load balancer or another reverse proxy sits in front of Levelrail, a 502 can come from that proxy. Check its own logs for the upstream address it tried. See [domains and ingress](/domains-and-ingress) for how the domain reaches the app.

## Frequently asked questions

### The app works on its own port but the domain shows 502. What now?

Check the domain points at this server and that the app is the target for that domain. Then compare the port with `apps listening-ports web`. A working port with a 502 on the domain usually means the route or the port setting does not match.

### I restarted the app and it still returns 502. What next?

Run `apps diagnose web` and read the report. If the logs show the app exits on start, fix that error first. Restarting alone does not change a crashing app.
