---
title: "Cloudflare Tunnel"
description: "Expose the control plane through a Cloudflare Tunnel with no open inbound port: set the token, check connector health and remove it."
"og:url": "https://docs.levelrail.com/cloudflare-tunnel"
---

Cloudflare Tunnel runs the official `cloudflared` container next to the control plane. The container dials out to Cloudflare with a tunnel token from your own account, so visitors reach you through Cloudflare without any inbound port open on the server.

<Warning>
Not yet proven. It is covered by reconciler, API and CLI unit tests, but nobody has recorded a run with a real Cloudflare account. Try it on a test server first.
</Warning>

## What it does

- Starts one container named `<brand>-cloudflared` (for example `levelrail-cloudflared`) from `cloudflare/cloudflared`, running `tunnel --no-autoupdate --metrics 127.0.0.1:20241 run`. The image tag is pinned and can be overridden with `APP_CLOUDFLARED_IMAGE`.
- Passes the token to the container as the `TUNNEL_TOKEN` environment variable. The token is stored encrypted in the platform's secrets store and is never returned by the API, CLI or MCP.
- Keeps the container converged: it creates it when enabled, restarts it if it stopped, recreates it when the image or token changes, and removes it when you disable or disconnect. A keyed hash on a container label detects token changes; the label never holds the token.
- Only replaces or removes a container this control plane created. A different container with the same name is left alone and reported as an error.
- Does not configure Cloudflare for you. Which hostname goes to which service is set on Cloudflare's side, in the Zero Trust dashboard.

It is a different credential from the DNS-01 token in `domains cloudflare-dns`, and it does not replace [Run behind Cloudflare](/behind-cloudflare), which covers the orange cloud proxy.

## Requirements

The control plane needs its secrets master key. Without one, `PUT` and `DELETE` answer `501`. There is no experimental switch: the tunnel does nothing until you save a token and enable it.

## Set it up

1. In the Cloudflare dashboard, go to Networking, Tunnels, create a tunnel and copy its token (only the token value, not the whole install command).
2. Open the tunnel's Routes tab, choose Add route, then Published application, and set a service URL the `cloudflared` container can reach: `https://host.docker.internal:443` for apps behind the ingress, or `http://host.docker.internal:8080` for the dashboard. See [Reach your services](#reach-your-services).
3. Give the token to Levelrail, in the dashboard under Settings, Cloudflare Tunnel, or with the CLI:

```
levelrail-cli cloudflare-tunnel set --token-stdin < tunnel-token.txt
levelrail-cli cloudflare-tunnel get
```

The token can come from `--token-stdin`, the `APP_CLOUDFLARE_TUNNEL_TOKEN` environment variable of the shell running the CLI, or `--cf-tunnel-token TOKEN` (visible in the process list and shell history). A token is required the first time you enable the tunnel. Later calls may omit it to keep the stored token. `--enabled=false` stops the container and keeps the token.

The same settings are available over `GET`, `PUT` and `DELETE /api/v1/settings/cloudflare-tunnel`, and as a read-only `get_cloudflare_tunnel_status` MCP tool. `PUT` trims the token and rejects anything that is not a tunnel token. Omitting `enabled` keeps the current value.

## Reach your services

The container runs on the default Docker bridge and has `host.docker.internal` mapped to the host gateway. Point the public hostname at the ingress through that name, for example `https://host.docker.internal:443` with the origin server name set to your domain. Use your ingress port if you changed it.

A service that listens on `127.0.0.1` only (the dashboard does by default when `APP_DASHBOARD_URL` is `https`) is not reachable from the bridge. Route through the ingress, or set `APP_CLOUDFLARED_NETWORK=host` on the control plane and use `http://localhost:PORT`. Host networking lets the connector reach every loopback service on the machine, and an enforcing Docker guard also needs `APP_DOCKER_GUARD_ALLOW_HOST_NETWORK=true`. ### Host firewall

A host firewall such as `ufw` can drop traffic from the Docker bridge to the host. The connector then shows `connected`, but visitors get a 502 and the connector logs show a dial timeout. Allow the bridge to reach the ports your routes use:

```
sudo ufw allow in on docker0 to any port 443 proto tcp
sudo ufw allow in on docker0 to any port 8080 proto tcp
```

## Check status

`cloudflare-tunnel get` returns `enabled`, `has_token`, `status` and a `message` when something is wrong. Health comes from `cloudflared`'s own `/ready` endpoint, asked from inside the container, so no port is published.

| Status | Meaning |
| --- | --- |
| `connected` | `cloudflared` reports at least one active connection to Cloudflare. This does not test your public hostname routes. |
| `connecting` | The container started recently and has no connection yet. |
| `error` | Enabled but not working: no token, a refused token, a crash loop, no connection to Cloudflare, a name conflict, or a create or start failure. The message has the reason. |
| `disconnected` | Disabled or never configured. |

Status updates on the reconcile pass, so it can lag by one interval.

## Connector logs

Read recent `cloudflared` output in the dashboard card or with `levelrail-cli cloudflare-tunnel logs --lines 200`. The tunnel token is redacted. Logs need the root ability (`GET /api/v1/settings/cloudflare-tunnel/logs`) and exist only while the connector container does.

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

```
levelrail-cli cloudflare-tunnel disconnect
```

This disables the tunnel, deletes the stored token and removes the container. It is safe to run twice. Then delete the tunnel and its public hostnames in Cloudflare, otherwise the DNS records keep pointing at a tunnel with no connector.

## Known gaps

- Not proven on a real host or a real account. The health check, the refused token detection, `host.docker.internal` routing and host networking all need that run.
- A refused token is recognised from `cloudflared` log text, which can change between versions. It then shows as a generic connection error.
- One connector, on the control plane host only.
