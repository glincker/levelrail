---
title: "App ports and exposure"
description: Change an app's container port live, choose between proxy-only and direct IP and port access, and test reachability, without port fights between apps.
"og:url": "https://docs.levelrail.com/app-exposure"
---

Many apps declare the same container port (3000, 8080). That is fine: Docker gives each container its own host port, and the embedded ingress routes by hostname on ports 80 and 443, so apps never compete for those. The **Network** tab of an app adds the controls for the cases where you want more.

## Who can reach this app

The **Network** tab starts with one row per domain and published port, and who gets through: the internet, listed addresses, your local network, or this machine only. It is read from the live firewall rules and port bindings. A port that skips the web firewall and the sign-in is marked.

Four presets change it. Each shows the result and any side effects first, and offers an undo.

| Preset | What it does |
|---|---|
| Public | Removes the address limit and the sign-in |
| Local network only | Lets in private and link local addresses, plus any you add. Loopback and container networks stay out |
| Only these addresses | Lets in the addresses and ranges you list |
| Login required | Turns on the app's sign-in |

The address presets create ordinary [web firewall](/firewall) rules for each domain, visible in the rule list. The other presets use the existing sign-in setting.

- Your own address is added when the preset would shut you out. Domains that also serve the dashboard are refused.
- Certificates keep renewing: HTTP validation is answered before the firewall runs.
- Webhooks from outside services stop unless you keep their path open, for example `/webhooks/*`. A sign-in stops them too.
- Published ports, wildcard domains and the separate URLs of kept deploys are not covered. A domain added later needs the preset applied again.
- Networks in `172.16.0.0/12` are not part of the local preset either, because Docker uses that range.
- An open path skips the address limit. Bans, attack mode and bot protection still apply to it.
- Tailscale and other `100.64.0.0/10` addresses are not part of the local preset. Add the range if you need it.

```bash
levelrail-cli apps access web who
levelrail-cli apps access web local --open-path '/webhooks/*' --preview
levelrail-cli apps access web only --address 203.0.113.0/24
levelrail-cli apps access web login
levelrail-cli apps access web public
```

The API is `GET /api/v1/apps/{name}/reach` and `GET .../reach/plan`, which returns the calls that apply a preset and changes nothing.

### On a home server, Mac or Windows

- **Local instance** (the `dev` command on macOS, Windows or Linux): the dashboard and domains listen on `127.0.0.1`, so only that machine opens them and the address presets are refused as unnecessary. A port published on every interface can still be reachable from your network.
- **Managed VM on a Mac**: only the dashboard and web ports are forwarded, on `127.0.0.1`.
- **Behind a proxy**: address rules need the visitor's address. Until the proxy is [listed as trusted](/behind-an-existing-proxy), the address presets are refused.
- **Behind a tunnel or proxy on the same server**: when you, or a visitor in the last hour, arrive from a loopback or container address, the address presets are refused, because everyone behind the tunnel would share that address. This includes running the CLI on the server itself.
- **Control plane in a container on a VM based Docker engine** (Docker Desktop and similar): visitors can all appear as one private address, so the address presets are refused.

**Settings > Firewall** says in one short paragraph which of these applies. The host firewall is only managed on Linux with ufw.

## Modes

| Mode | What it does | URLs |
|---|---|---|
| Through the proxy (default) | The app is only reachable through the ingress, by its domain or the automatic `sslip.io` hostname. Other apps on the server reach it by name. No host port is opened. | `https://app.example.com`, `https://web.1-2-3-4.sslip.io` |
| Direct IP and port | The container is also published on a host port on every interface, and an allow rule for that port is added to the [host firewall](/host-firewall). | `http://203.0.113.10:24100` |

Direct mode is plain HTTP. It bypasses TLS, basic auth and sign-in gates configured on the domain, so use it to check that an app runs, not as its public address. It is only available for apps on the control plane's own node.

## Change the port or mode

In the app's Network tab, edit the container port and pick a mode, then choose **Preview changes**. The preview lists exactly what changes (container port, host port, bind address, firewall rule) and whether the container is recreated. **Apply** writes the desired state and the reconcilers do the rest: the proxy is retargeted, and only the container is recreated (the image is not rebuilt or pulled). A running container whose published port or bind address no longer matches the desired state is removed and recreated on the next reconcile pass (a change of container port, host port or bind address always does this); `PUT .../exposure` answers with `outcome` of `unchanged`, `applied` or `recreating`. Pinned host ports cannot overlap, so a brief gap during the recreate is expected. Creating or updating an app with a `host_port` that another app, the control plane or a local process holds is refused with 409 naming the holder. While a redeploy is in flight, `GET .../network` keeps reporting the serving container's host port with `rollout_in_progress: true`. Every change is recorded in the app's activity. **Switch back to proxy only** reverses it in one click and removes the firewall rule it added.

```bash
levelrail-cli apps exposure web                                 # show mode, URLs, host ports in use
levelrail-cli apps exposure web --port 8000 --preview           # dry run
levelrail-cli apps exposure web --mode direct --host-port 24100 # publish and open the firewall
levelrail-cli apps exposure web --mode proxied                  # back to proxy only
levelrail-cli apps exposure web check                           # probe reachability
```

`apps ports` is an alias of `apps exposure`. The API is `GET|PUT /api/v1/apps/{name}/exposure`, plus `POST .../exposure/preview` and `POST .../exposure/check`.

## Host port choice and conflicts

Leave the host port empty and a free one is picked from `20000-29999` (override with `APP_EXPOSURE_PORT_RANGE=lo-hi`), below Docker's own ephemeral range. The pick avoids ports held by this control plane (80, 443, 8080, 8088, 8443, 9443, the configured ingress and SSH ports), pinned ports and streams of other apps, ports bound by other running containers, and anything the kernel reports as listening on the host. A port you choose that is held is refused with who holds it. [TCP streams](/udp-ports#tcp-streams-and-taken-ports) follow the same rule. The table at the bottom of the panel lists the ports in use by apps and the control plane.

## Open on my network for a while

The locked QR code of an app that only this server can reach offers **Open on my network**. It publishes the app on the server's private network address, opens the matching firewall rule, and restores the previous exposure when the time is up or when you choose **Close now**. The container restarts both times. It is plain HTTP and anyone on that network can reach it. If your router or cloud forwards the port to the internet, so can others.

```
levelrail-cli apps open-network web --for 1h
levelrail-cli apps open-network web --preview
levelrail-cli apps open-network web --close
```

Durations come from the runtime settings `networking.lan_open_default_duration` (1h) and `networking.lan_open_max_duration` (8h). A manual exposure change made while it is open is kept, and a manual exposure takes over from the opening. It is refused for apps on another node, in the managed macOS VM, without an HTTP port, already published beyond this server, protected or in a deploy freeze, or when the server has no private address. Agent tokens cannot open or close it. If the control plane is down when the time is up, the app stays open until it starts again.

## Test reachability

**Test from here** connects to the container's published port and requests the app's readiness path (or `/`), then does the same through the direct port and through the ingress URL. It reports the status code and latency, and which hop failed:

| Failure | Meaning |
|---|---|
| Container not running | Nothing to reach. Start or redeploy the app. |
| Container not listening | Up, but nothing answers on the published port: wrong container port, or still starting. |
| Firewall closed | The server address does not answer on the direct port: host firewall or cloud security group. |
| Certificate not issued | The ingress serves its temporary certificate while the public CA is retried. |
| Proxy route missing | The ingress answered 404: the domain is not attached to this app. |
| Upstream failing | The route exists but the app returns 502 to 504. |

The probe runs from the control plane host only. It cannot prove a port is open to the whole internet: use an outside check for that.

## Certificates when many apps start at once

Automatic hostnames and domains are issued by the embedded ACME client, which serializes challenges on the single port 80 and 443 listeners and backs off on its own after a failure. If the public CA rejects or throttles a host (a rate limit, closed ports, DNS), the host keeps answering over HTTPS with a certificate from the platform's own CA, and the public CA is retried on the fallback certificate's renewal cycle (`APP_INGRESS_FALLBACK_CERT_LIFETIME`, default `6h`). The reason (`rate_limited`, `unreachable`, `dns`, `caa`) is shown next to the certificate. See [Domains and ingress](/domains-and-ingress#firewall-ports-80-and-443).

Opening on the network is limited to the subnet of the chosen private address, enforced in the `DOCKER-USER` chain (ufw does not filter Docker published ports). On Linux it is refused when that chain cannot be read or changed, and when the interface has no usable private subnet.

Behind NAT (home routers, carrier-grade NAT, cloud VMs with 1:1 NAT) the opening is allowed with the same enforced subnet limit, and the preview, API (`nat_reason`), CLI and dashboard warn about it. Check that your router does not forward the port.

### Hosts without a subnet limit

Hosts that are not Linux, such as macOS with Docker Desktop, have no `DOCKER-USER` chain. Opening there is refused unless a root user turns on `networking.lan_open_allow_unrestricted` (off by default). Then:

- The app is published on the private LAN IPv4 only, never on `0.0.0.0`. This relies on Docker honouring the host IP of a published port. Check from another device that the app answers only where you expect.
- Anyone on that network can reach it over plain HTTP. Do not use it on public Wi-Fi.
- It needs an extra confirmation in the dashboard and `--allow-unrestricted` in the CLI (`allow_unrestricted` in the API).
- It lasts at most `networking.lan_open_unrestricted_max_duration` (1h).
- An audit row `app.lan_open.opened_unrestricted` records it.
- It closes early when the setting is turned off, the server's network changes, or the port shows up on every interface.

It never applies on Linux, in the managed macOS VM, or when the server has only public addresses. Agent tokens cannot change these settings, and configuration files cannot turn the first one on.

```
levelrail-cli settings runtime set networking.lan_open_allow_unrestricted true --confirm-weakening
levelrail-cli apps open-network web --for 30m --allow-unrestricted
```
