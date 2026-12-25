---
title: "App names on your network without a DNS server"
description: "Open an app as photos.local from any phone or computer on your home or office network. No DNS server, no public domain and nothing to install."
"og:url": "https://docs.levelrail.com/lan-names"
---

Turn this on and your server answers for names such as `photos.local` on the networks it is attached to. It uses multicast DNS, the same method printers and media boxes use, so phones and computers find the app on their own.

If you run Pi-hole, AdGuard Home or Technitium and want names under your own zone, see [app names in your DNS server](/lan-dns). Both can be on at the same time.

Status: covered by tests that stand in for the network. It has not yet been run on a real home network.

## Turn it on

1. Go to **Settings, Platform, Ingress** and open **App names without a DNS server**.
2. Turn on **Answer for .local names on this network**.
3. Press **Add** next to an app. It gets the domain `<app>.local`.

From the CLI:

```sh
levelrail-cli domains lan-names on
levelrail-cli domains lan-names add photos
levelrail-cli domains lan-names status
```

`add --all` gives a name to every app that has none. **Give new apps a .local name** (CLI: `new-apps on`) does it for each app created later without a domain, unless an apps base domain is set.

To take a name away, remove the domain from the app. Devices are told to forget it.

Access rules belong to one domain. An app with a sign-in, a password or an access policy on another domain therefore cannot get a `.local` name, because the name would go around the rule. `add --all` leaves such apps out, and `status` lists them with the reason.

## Which names are answered

| State | Meaning |
| --- | --- |
| Answering | Devices on the network find the name |
| Checking | The server is asking whether another device uses the name |
| Waiting for you | Somebody typed a `.local` domain on an app, and an account with the root ability has to allow it |
| Name in use | Another device has the name, and its address is shown. The server steps back and tries again later |
| No network | The server has no private network address |
| Not supported | The name has more than one part before `.local` |

Everyone who can deploy an app can pick its domain. A typed name therefore waits for approval, so that an app cannot take the name of your router or NAS while that device is off. An approval is for one app only. A name that the server itself gives to a new app needs no approval. The names `router`, `nas`, `gateway`, `printer`, `wpad` and `isatap` always wait: people use the first four for real devices, and devices look up the last two on their own to find a proxy or a tunnel.

## HTTPS

`.local` names are not public, so they get a certificate from this server's own certificate authority. Browsers warn until a device trusts it. See [trust internal certificates](/domain-certificates#trust-internal-certificates-on-your-laptop).

## When a device does not find the name

- **Firewall on the server.** Devices send their question to UDP port 5353. Allow it from your own network only, for example `sudo ufw allow from 192.168.1.0/24 to any port 5353 proto udp`.
- **Another network.** Multicast does not cross routers, so a guest Wi-Fi, a VLAN or a VPN does not see the names unless the router repeats multicast DNS. Some access points also block it between Wi-Fi clients.
- **Server in a container.** The server needs the network of its host (`network_mode: host`, as in the supplied compose file). Without it, the card shows a container address instead of your network.
- **Old device.** Current versions of macOS, iOS, Android and Windows look up `.local` names themselves. A Linux desktop needs Avahi with `nss-mdns`, or `systemd-resolved` with multicast DNS turned on.

Only questions from the server's own networks are answered, and only with its private address. The proxy also refuses requests for a `.local` name that come from a public address.

## Settings

| Setting | Default | What it does |
| --- | --- | --- |
| `networking.lan_names_refresh_interval` | `15s` | How often the answered names are compared with the app domains and networks |
| `networking.lan_names_conflict_retry` | `5m` | How long a name that another device uses rests before the next try |

They apply without a restart.
