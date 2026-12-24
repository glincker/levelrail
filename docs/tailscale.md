---
title: "Tailscale"
description: "Reach the dashboard and your apps privately over your Tailscale network, with HTTPS and no open inbound port."
"og:url": "https://docs.levelrail.com/tailscale"
---

Open the dashboard and chosen apps from any device on your tailnet, over HTTPS,
with no inbound port open. Nothing is public unless you say so.

Use Tailscale for private access. To publish apps on your own domain, use the
[Cloudflare Tunnel](/cloudflare-tunnel). Both can run at the same time.

## Pick a mode

| Mode | Use it when | What Levelrail does |
| --- | --- | --- |
| Container | Tailscale is not on the server | Runs the official `tailscale/tailscale` container and keeps it serving what you choose |
| Host | Tailscale is already on the server or NAS | Detects it, shows its status and gives you the commands. It never changes it |

## Before you start

In the Tailscale admin console:

1. On the **DNS** page, turn on **MagicDNS** and **HTTPS Certificates**.
2. For container mode, on the **Keys** page, create an auth key. A one-off key is
   enough. A tagged key is a good choice, since tagged devices do not expire.

An OAuth client secret (`tskey-client-...`) also works. It needs at least one tag.

## Connect with a container

```bash
levelrail-cli tailscale connect --auth-key-stdin --hostname my-server < auth-key.txt
levelrail-cli tailscale serve
levelrail-cli tailscale serve --app web
levelrail-cli tailscale status
```

The dashboard gets port 443, so its address is `https://my-server.<tailnet>.ts.net`.
Each app gets its own port, or the one you pass with `--port`.

The auth key is stored encrypted. The API and CLI never return it. The container
joins the tailnet with userspace networking, so it needs no extra privileges and
exposes nothing except the services you choose.

An app served this way is reached directly. Sign-in rules, basic auth and other
settings of the app's domains do not apply at this address. Your Tailscale access
rules decide who can open it.

## Use Tailscale already on the server

```bash
levelrail-cli tailscale status
```

If Tailscale is found, this prints its status and a `tailscale serve` command for the
dashboard and for each app with a fixed host port. Run the ones you want yourself.

On Synology the command is `/var/packages/Tailscale/target/bin/tailscale`, run as
root over SSH. When Levelrail itself runs in a container it cannot see Tailscale on
the host. Use container mode, or mount the socket and set `APP_TAILSCALE_SOCKET`.

## Open an address to the internet

Funnel makes one address public. It needs the `funnel` node attribute in your
Tailscale policy file and works on ports 443, 8443 and 10000 only.

```bash
levelrail-cli tailscale serve --app web --public --confirm-public --otp 123456
```

Anyone on the internet can then open the address. Every public address needs a code
from your authenticator app. Sign-in rules, basic auth and other settings of the app's
domains do not apply there, so the app must protect itself.

## Domains that point at a tailnet address

A public certificate authority cannot check a domain that only leads to a tailnet
address. Levelrail detects this, sets the domain's reach mode to `tailnet` and stops
asking for a public certificate. For a trusted certificate on your own domain, connect
a DNS provider and use `dns01`:

```bash
levelrail-cli domains reach set app.example.com dns01
```

## Pause or disconnect

```bash
levelrail-cli tailscale pause
levelrail-cli tailscale disconnect
```

`pause` stops the container and keeps the key, the device and your list of served
addresses. `disconnect` logs the device out, forgets the key and removes the container,
its volume and its network. It does not touch Tailscale on the host. The device can
stay listed on the Machines page until you delete it there.

## Problems

| Problem | Fix |
| --- | --- |
| `bad_key` | The key is used, expired or revoked. Create a new one and connect again |
| `bad_tags` | Allow the key's owner to use the tag in the policy file |
| `needs_login` | The device was logged out or its key expired. Connect with a new key |
| `needs_approval` | Approve the device on the Machines page |
| `https_disabled` | Turn on MagicDNS and HTTPS Certificates on the DNS page |
| `funnel_not_allowed` | Add the `funnel` node attribute. The address stays private until then |
| `firewall` | Run the `ufw` command shown in the status |
| `app_unreachable` | Check that the app is running on this server and has a web port |

To move to another tailnet, disconnect first and then connect with the new key.
