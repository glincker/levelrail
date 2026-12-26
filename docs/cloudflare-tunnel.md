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

Routes (which hostname reaches which service) can be added in Cloudflare by hand,
or created by Levelrail when a Cloudflare account is connected. One connector runs,
on the control plane host.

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

The dashboard card shows **Healthy**, **Connecting**, **Connector is not running** or **Off**,
with a message when something is wrong. A connected tunnel with no routes asks you to add one. `cloudflare-tunnel get` returns
`enabled`, `has_token`, `status` and `message`.

| Status | Meaning |
| --- | --- |
| `connected` | `cloudflared` reports at least one active connection to Cloudflare. This does not test your public hostname routes. |
| `connecting` | The container started recently and has no connection yet. |
| `degraded` | Connected to Cloudflare, but a firewall on this host drops traffic from the connector network, so visitors time out. The status shows the subnet and the commands to run. See [the host firewall](#host-firewall). |
| `error` | Enabled but not working: no token, a refused token, a crash loop, no connection to Cloudflare, a name conflict, or a create or start failure. The message has the reason. |
| `disconnected` | Disabled or never configured. |

Status updates on the reconcile pass, so it can lag by one interval.

## Reach your services

The container runs on its own network, `Levelrail-cloudflared-edge` (`<Brand>-cloudflared-edge`, the product name with its capital letter, as network names are case sensitive), and has `host.docker.internal` mapped to the host gateway. No other container can be attached to that network through Levelrail, and traffic between containers on it is off. A tunnel created by an earlier release is recreated on it once. Point the public hostname at the ingress through that name, for example `https://host.docker.internal:443` with the origin server name set to your domain. Use your ingress port if you changed it.

To publish an app under a second hostname, one the app does not list as a domain, set both **HTTP Host Header** and **Origin Server Name** in the route's additional settings to a domain the app already serves with a certificate. Leave certificate verification on.

A service that listens on `127.0.0.1` only (the dashboard does by default when `APP_DASHBOARD_URL` is `https`) is not reachable from the connector. Route through the ingress, or set `APP_CLOUDFLARED_NETWORK=host` on the control plane and use `http://localhost:PORT`. Host networking lets the connector reach every loopback service on the machine, and an enforcing Docker guard also needs `APP_DOCKER_GUARD_ALLOW_HOST_NETWORK=true`.

## Check a hostname and read the routes

The tunnel page lists each route the running connector received, with its service, and marks one the connector recently failed to reach. While that happens the status is `degraded`, not `connected`. It reads the connector's own log, so no Cloudflare API access is needed.

```bash
levelrail-cli cloudflare-tunnel routes
levelrail-cli cloudflare-tunnel check app.example.com
```

`check` requests the public hostname and explains the answer: `502` the service is unreachable, `1033` or `530` no connector is running, `404` the tunnel has no route for that name. It only requests public addresses. `this_server` in the JSON answer is true only when the request arrived at this Levelrail instance over `https` and the name is the primary domain or a tunnel route to the dashboard, so an app hostname never counts; first run setup checks it before it offers to move you to the new address.

Cloudflare's free certificate covers the zone and one subdomain level, so `*.sub.example.com` is not covered. An `https` service given by IP address needs **Origin Server Name** or **No TLS Verify** in the route settings.

On Synology DSM, firewall rules are set under **Control Panel > Security > Firewall**, not with `ufw`.

## Serve the dashboard through a tunnel

With the Cloudflare account connected, **Domains** can create the tunnel route and DNS record for the dashboard and start the connector. It shows the changes first and replaces an existing record, route or connector only after you confirm. This puts the admin sign-in on the internet, so turn on two-factor sign-in or Cloudflare Access.

```bash
levelrail-cli cloudflare-tunnel dashboard panel.example.com --dry-run
levelrail-cli cloudflare-tunnel dashboard panel.example.com
```

After applying, Levelrail requests the new address. Once it reaches this server over `https`, the dashboard URL setting is changed to it, so invite and setup links use it, and sign-in over plain `http` is refused from then on. Until the check passes the old URL stays; run the command again to retry.

With no primary domain set, a saved `https` dashboard URL on a public host is also the address for git provider connections, webhooks and the built-in app sign-in. An `http`, local or private network address does not count.

If passkeys are registered on the current dashboard host, a new URL stops them working. The preview says so, and applying needs the confirmation in the dashboard or `--accept-passkey-reset`.

## Publish an app through a tunnel

Publishing creates the tunnel route and DNS record for a hostname and adds it to the app. It needs a connected Cloudflare account. In the dashboard, open the app, then **Domains**, and use **Publish through Cloudflare tunnel**. It is also available in the CLI and API. In the CLI, `--dry-run` shows the recommended path and the changes first, applying needs `--otp` and the `plan_hash` of the reviewed plan (the CLI and dashboard send it; a request without it is refused, so update an older CLI), and unpublishing removes only what publishing created. Publishing also works for static sites and proxied domains, see [Private app tunnel](/app-tunnel#make-it-public-instead).

```bash
levelrail-cli domains publish app.example.com --app myapp --dry-run
levelrail-cli domains publish app.example.com --app myapp --otp 123456
levelrail-cli domains unpublish app.example.com --app myapp --otp 123456
```

### Leftover addresses

If the app or domain behind a published hostname is gone, the tunnel route and DNS record can stay in Cloudflare. The tunnel settings page lists these under **Addresses that point at nothing**, each with a **Remove** button, and the Status page raises one item per address. Seeing and removing them needs root.

## Upgrading from an earlier release

The connector moves to its own network, `Levelrail-cloudflared-edge`, with a new subnet. Firewall rules written for `docker0` or `172.16.0.0/12` no longer match it, so on a host with `ufw` or a similar firewall the public URL can time out while the connector still reaches Cloudflare. The status then reads `degraded` on the dashboard card, in `levelrail-cli cloudflare-tunnel get`, in the API and in the doctor, with the exact commands. Run them on the host. Levelrail never changes the firewall itself, and the notice stays until the connector can reach the host.

## Visitor addresses

Unless the connector uses host networking, Levelrail restores the visitor's address from the `Cf-Connecting-Ip` header. Rate limits, abuse and geo rules, token network allowlists, sessions, access logs and the audit log then see each visitor, both on app routes and on the dashboard and API. There is nothing to turn on.

- The header is believed only while the tunnel is enabled, and only from the current address, on its own network, of the connector container this control plane created. A new address is picked up automatically, within `APP_CLOUDFLARED_TRUST_MAX_AGE`.
- While the tunnel is enabled, the ingress removes the header from any other source before your app sees it. Proxies you list as trusted keep theirs.
- The other forwarding headers are unchanged. Listing the connector or its network range in `APP_INGRESS_TRUSTED_PROXIES` is not needed for client addresses.
- With `APP_CLOUDFLARED_NETWORK=host`, visitor addresses are not restored. The connector shares the host's addresses with every local process, so the header cannot be believed, and the ingress removes it. The tunnel status message says so.
- A setup where the connector's connections do not arrive from its container address, such as some desktop Docker runtimes, keeps the previous behavior.
- Do not attach other containers to the connector network by hand. A neighbour on that network could impersonate the connector.

## Connector logs

Choose **Show connector logs** on the dashboard card, or run `levelrail-cli cloudflare-tunnel logs --lines 200`. The tunnel token is redacted. Logs need the root ability (`GET /api/v1/settings/cloudflare-tunnel/logs`) and exist only while the connector container does.

## Troubleshooting

<AccordionGroup>
<Accordion title="Degraded, or visitors get a 502 or a timeout">

<span id="host-firewall" />

Levelrail checks this by dialing the host from a short lived container on the connector network (`APP_CLOUDFLARED_PROBE_IMAGE`, repeated every `APP_CLOUDFLARED_PROBE_INTERVAL`, or `APP_CLOUDFLARED_PROBE_RETRY` while blocked). It checks the host ports your tunnel routes name, or the ingress and dashboard ports when none is named. Nothing is checked with host networking.

A host firewall such as `ufw` can drop traffic from the connector network to the host. The connector logs then show a dial timeout. The network's subnet comes from `APP_NETWORK_POOL` (default `10.88.0.0/14`, on Podman `10.200.0.0/14`), not from Docker's `172.16.0.0/12`, so rules written for `docker0` or that range no longer cover it. Allow its subnet to reach the ports your routes use:

```bash
subnet=$(docker network inspect Levelrail-cloudflared-edge -f '{{(index .IPAM.Config 0).Subnet}}')
sudo ufw allow from "$subnet" to any port 443 proto tcp
sudo ufw allow from "$subnet" to any port 8080 proto tcp
```

</Accordion>
<Accordion title="Status is Error">

Read the message on the card, then the connector logs. If Cloudflare refused the token, copy it again from the tunnel and save it. A container with the same name that this control plane did not create is left alone and reported here, so rename or remove it.

</Accordion>
<Accordion title="The dashboard URL does not load">

A dashboard that listens on `127.0.0.1` only is not reachable from the connector. Route it through the apps URL, or see [Reach your services](#reach-your-services).

</Accordion>
</AccordionGroup>

## API and settings

`GET`, `PUT` and `DELETE /api/v1/settings/cloudflare-tunnel`. `GET .../cloudflare-tunnel/routes`, `POST .../cloudflare-tunnel/check` and `POST /api/v1/settings/dashboard-tunnel` need root. `PUT` trims the token and rejects anything that is not a tunnel token. Omitting `enabled` keeps the current value.

The container is named `<Brand>-cloudflared` (for example `Levelrail-cloudflared`) and runs `tunnel --no-autoupdate --metrics 127.0.0.1:20241 run`. The token reaches it as `TUNNEL_TOKEN`. Health comes from `cloudflared`'s own `/ready` endpoint, asked from inside the container, so no port is published. A keyed hash on a container label detects token changes; the label never holds the token.

This token is separate from the DNS-01 token in `domains cloudflare-dns`. For the orange cloud proxy, see [Run behind Cloudflare](/behind-cloudflare).

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_CLOUDFLARE_TUNNEL_SETUP_WAIT` | `30s` | how long dashboard setup waits for the new address before keeping the old URL |
| `APP_CLOUDFLARE_TUNNEL_CHECK_TIMEOUT` | `15s` | limit for one hostname check |
| `APP_CLOUDFLARED_ORIGIN_ERROR_WINDOW` | `10m` | how long a failed request keeps a route marked unreachable |
| `APP_CLOUDFLARED_IMAGE` | pinned tag | Image override or mirror |
| `APP_CLOUDFLARED_PROBE_IMAGE` | `alpine:3.20` | image for the origin check |
| `APP_CLOUDFLARED_PROBE_INTERVAL` | `5m` | time between origin checks |
| `APP_CLOUDFLARED_PROBE_RETRY` | `1m` | time between checks while blocked |
| `APP_CLOUDFLARED_PROBE_TIMEOUT` | `1m` | limit for one check, image pull included |
| `APP_CLOUDFLARED_PROBE_DIAL_SECONDS` | `3` | dial timeout per port |
| `APP_CLOUDFLARED_NETWORK` | bridge | `host` for loopback-only services |
| `APP_CLOUDFLARED_METRICS_ADDR` | `127.0.0.1:20241` | Metrics address used for the health check |
| `APP_CLOUDFLARED_CONNECT_GRACE` | `1m` | How long a new container reports `connecting` |
| `APP_CLOUDFLARED_RECHECK` | `5s` | Recheck delay while connecting |
| `APP_CLOUDFLARED_CHECK_TIMEOUT` | `5s` | Timeout of one health check or connector address lookup |
| `APP_CLOUDFLARED_TRUST_MAX_AGE` | `2s` | How long a looked up connector address is reused, at most `5s` |
| `APP_CLOUDFLARED_CRASH_RESTARTS` | `3` | Restarts that count as a crash loop |
| `APP_CLOUDFLARED_LOG_LINES` | `40` | Log lines scanned for a refused token |
| `APP_CLOUDFLARED_LOGS_LINES` | `200` | Default lines returned by the logs view |
| `APP_CLOUDFLARED_LOGS_MAX_LINES` | `1000` | Most lines one logs request returns |
| `APP_CLOUDFLARED_HOSTNAMES_TTL` | `30s` | How long the routed hostnames read from the log are reused |

## Security notes

- The token lets anyone who holds it run a connector for your tunnel. Treat it like a password and rotate it in Cloudflare if it leaks, then run `set --token-stdin` with the new token. The container is recreated with it.
- The token is visible in the container's environment to anything with access to the Docker socket on the host, like other credentials the platform injects into containers.
- Changing settings needs the root ability. Reading status needs read access.
- The tunnel exposes only the hostnames that have a route. Levelrail adds routes only when you publish a hostname, set up the dashboard tunnel or edit tunnel hostnames. Add Cloudflare Access policies for anything that should not be public, and keep your own login in front of the dashboard.
- Traffic reaches the server from the `cloudflared` container. See [Visitor addresses](#visitor-addresses) for how the real client address is restored.

## Remove it

Choose **Disconnect** on the dashboard card, or run:

```
levelrail-cli cloudflare-tunnel disconnect
```

This disables the tunnel, deletes the stored token and removes the container. It is safe to run twice. Then delete the tunnel and its public hostnames in Cloudflare, otherwise the DNS records keep pointing at a tunnel with no connector.
