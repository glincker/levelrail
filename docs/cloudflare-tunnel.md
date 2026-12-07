---
title: "Cloudflare Tunnel"
description: "Publish apps and the dashboard through your Cloudflare account with no open inbound port. Paste a tunnel token and Levelrail runs the connector."
"og:url": "https://docs.levelrail.com/cloudflare-tunnel"
---

Put your server online without opening an inbound port. Paste a tunnel token
from your Cloudflare account and Levelrail runs the connector for you.

## What you get

<span id="what-it-does" />

- Built in: Levelrail runs the official `cloudflared` container next to the
  control plane, and it dials out to Cloudflare.
- Kept running: it is started, restarted if it stops, and recreated when the
  image or token changes.
- Health and logs in the dashboard and CLI.
- A protected token: stored encrypted and never returned by the API, CLI or MCP.

Which hostname reaches which service is set in Cloudflare. One connector runs, on
the control plane host.

## Turn it on

<span id="set-it-up" />
<span id="requirements" />

First, in the Cloudflare dashboard:

1. Go to Networking, Tunnels, create a tunnel and copy its token (only the token
   value, not the whole install command).
2. Open the tunnel's Routes tab, choose Add route, then Published application,
   and set a service URL: `https://host.docker.internal:443` for apps behind the
   ingress, or `http://host.docker.internal:8080` for the dashboard. See
   [Reach your services](#reach-your-services).

Then give the token to Levelrail:

<Tabs>
<Tab title="Dashboard">

1. Open **Settings**, then **Cloudflare Tunnel**.
2. Paste the token into **Tunnel token**.
3. Turn on **Enabled** and choose **Save**.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli cloudflare-tunnel set --token-stdin < tunnel-token.txt
levelrail-cli cloudflare-tunnel get
```

</Tab>
<Tab title="AI agent">

Ask your agent: "Is the Cloudflare Tunnel connected?" It uses the read-only MCP
tool `get_cloudflare_tunnel_status`. Save the token yourself in the dashboard or
CLI, so it never passes through a chat.

</Tab>
</Tabs>

The control plane needs its secrets master key to store the token. Without one,
saving and disconnecting answer `501`. The tunnel does nothing until you save a
token and enable it.

The CLI also reads the token from the `APP_CLOUDFLARE_TUNNEL_TOKEN` environment
variable of the shell running it, or `--cf-tunnel-token TOKEN` (visible in the
process list and shell history). A token is required the first time you enable
the tunnel. Later calls may omit it to keep the stored token. `--enabled=false`
stops the container and keeps the token.

## What you see

<span id="check-status" />

The dashboard card shows **Connected**, **Connecting**, **Error** or **Off**,
with a message when something is wrong. `cloudflare-tunnel get` returns
`enabled`, `has_token`, `status` and `message`.

| Status | Meaning |
| --- | --- |
| `connected` | `cloudflared` reports at least one active connection to Cloudflare. This does not test your public hostname routes. |
| `connecting` | The container started recently and has no connection yet. |
| `error` | Enabled but not working: no token, a refused token, a crash loop, no connection to Cloudflare, a name conflict, or a create or start failure. The message has the reason. |
| `disconnected` | Disabled or never configured. |

Status updates on the reconcile pass, so it can lag by one interval.

## Reach your services

The container runs on the default Docker bridge and has `host.docker.internal` mapped to the host gateway. Point the public hostname at the ingress through that name, for example `https://host.docker.internal:443` with the origin server name set to your domain. Use your ingress port if you changed it.

A service that listens on `127.0.0.1` only (the dashboard does by default when `APP_DASHBOARD_URL` is `https`) is not reachable from the bridge. Route through the ingress, or set `APP_CLOUDFLARED_NETWORK=host` on the control plane and use `http://localhost:PORT`. Host networking lets the connector reach every loopback service on the machine, and an enforcing Docker guard also needs `APP_DOCKER_GUARD_ALLOW_HOST_NETWORK=true`.

## Connector logs

Choose **Show connector logs** on the dashboard card, or run `levelrail-cli cloudflare-tunnel logs --lines 200`. The tunnel token is redacted. Logs need the root ability (`GET /api/v1/settings/cloudflare-tunnel/logs`) and exist only while the connector container does.

## Troubleshooting

<AccordionGroup>
<Accordion title="Connected but visitors get a 502">

<span id="host-firewall" />

A host firewall such as `ufw` can drop traffic from the Docker bridge to the host. The connector logs then show a dial timeout. Allow the bridge to reach the ports your routes use:

```bash
sudo ufw allow in on docker0 to any port 443 proto tcp
sudo ufw allow in on docker0 to any port 8080 proto tcp
```

</Accordion>
<Accordion title="Status is Error">

Read the message on the card, then the connector logs. If Cloudflare refused the token, copy it again from the tunnel and save it. A container with the same name that this control plane did not create is left alone and reported here, so rename or remove it.

</Accordion>
<Accordion title="The dashboard URL does not load">

A dashboard that listens on `127.0.0.1` only is not reachable from the bridge. Route it through the apps URL, or see [Reach your services](#reach-your-services).

</Accordion>
</AccordionGroup>

## API and settings

`GET`, `PUT` and `DELETE /api/v1/settings/cloudflare-tunnel`. `PUT` trims the token and rejects anything that is not a tunnel token. Omitting `enabled` keeps the current value.

The container is named `<brand>-cloudflared` (for example `levelrail-cloudflared`) and runs `tunnel --no-autoupdate --metrics 127.0.0.1:20241 run`. The token reaches it as `TUNNEL_TOKEN`. Health comes from `cloudflared`'s own `/ready` endpoint, asked from inside the container, so no port is published. A keyed hash on a container label detects token changes; the label never holds the token.

This token is separate from the DNS-01 token in `domains cloudflare-dns`. For the orange cloud proxy, see [Run behind Cloudflare](/behind-cloudflare).

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_CLOUDFLARED_IMAGE` | pinned tag | Image override or mirror |
| `APP_CLOUDFLARED_NETWORK` | bridge | `host` for loopback-only services |
| `APP_CLOUDFLARED_METRICS_ADDR` | `127.0.0.1:20241` | Metrics address used for the health check |
| `APP_CLOUDFLARED_CONNECT_GRACE` | `1m` | How long a new container reports `connecting` |
| `APP_CLOUDFLARED_RECHECK` | `5s` | Recheck delay while connecting |
| `APP_CLOUDFLARED_CHECK_TIMEOUT` | `5s` | Timeout of one health check |
| `APP_CLOUDFLARED_CRASH_RESTARTS` | `3` | Restarts that count as a crash loop |
| `APP_CLOUDFLARED_LOG_LINES` | `40` | Log lines scanned for a refused token |
| `APP_CLOUDFLARED_LOGS_LINES` | `200` | Default lines returned by the logs view |
| `APP_CLOUDFLARED_LOGS_MAX_LINES` | `1000` | Most lines one logs request returns |

## Security notes

- The token lets anyone who holds it run a connector for your tunnel. Treat it like a password and rotate it in Cloudflare if it leaks, then run `set --token-stdin` with the new token. The container is recreated with it.
- The token is visible in the container's environment to anything with access to the Docker socket on the host, like other credentials the platform injects into containers.
- Changing settings needs the root ability. Reading status needs read access.
- The tunnel exposes only the hostnames you route in Cloudflare. Levelrail does not add any. Add Cloudflare Access policies for anything that should not be public, and keep your own login in front of the dashboard.
- Traffic reaches the server from the `cloudflared` container, so client addresses are not the visitor's. See [Run behind Cloudflare](/behind-cloudflare) for real client IP handling.

## Remove it

Choose **Disconnect** on the dashboard card, or run:

```
levelrail-cli cloudflare-tunnel disconnect
```

This disables the tunnel, deletes the stored token and removes the container. It is safe to run twice. Then delete the tunnel and its public hostnames in Cloudflare, otherwise the DNS records keep pointing at a tunnel with no connector.
