---
title: "App names in Pi-hole, AdGuard Home or Technitium"
description: "Write app names into the DNS server on your own network, so every device at home opens an app by name. No public domain and no DNS entry by hand."
"og:url": "https://docs.levelrail.com/lan-dns"
---

If you run Pi-hole, AdGuard Home or Technitium, Levelrail can keep your app names in it. Give an app the domain `photos.home.arpa`, and every device that uses that DNS server finds it. Remove the app or the domain, and the entry goes away.

Status: tested against stand-ins for the three server APIs. It has not yet been run against a real Pi-hole, AdGuard Home or Technitium server.

No DNS server at home? Your server can [answer for .local names itself](/lan-names).

## Connect a server

1. Go to **Settings, Platform, Ingress** and open **App names on your local network**.
2. Pick the server, and enter its address and credential.
3. Press **Test and preview**. You see the names that will be added and the names that are left alone.
4. Press **Connect and add the names**.

| Server | Credential |
| --- | --- |
| Pi-hole 6 or newer | An app password, from Settings, Web interface / API |
| AdGuard Home | User name and password |
| Technitium | An API token |

By default a Pi-hole app password can read the settings but not change them, so the preview works and the write fails with `http 403`. Allow it first: in Pi-hole open **Settings, All settings, Webserver and API** and turn on `webserver.api.app_sudo`, or run `pihole-FTL --config webserver.api.app_sudo true`. This gives every session that signs in with the app password the right to change Pi-hole settings.

The credential is stored encrypted and is never shown again.

A DNS server at home has a private address. Connections to private addresses are off by default, so the first test offers a button that turns on `networking.lan_dns_allow_private` for this feature only.

From the CLI, a command without `--plan-hash` only prints the plan and its hash:

```
levelrail-cli settings runtime set networking.lan_dns_allow_private true --confirm-weakening
levelrail-cli domains lan-dns connect http://192.168.1.2 --kind pihole --zone home.arpa --credential-env PIHOLE_PASSWORD
levelrail-cli domains lan-dns connect http://192.168.1.2 --kind pihole --zone home.arpa --credential-env PIHOLE_PASSWORD --plan-hash <hash>
levelrail-cli domains lan-dns status
```

## Which names are written

Every app domain under the zone (`home.arpa` unless you choose another), and the dashboard domain if it is under the zone. Each one points to the private address of this server. If you leave the address empty, it is detected on every sync, so a changed address is followed.

Once a server is connected, you can also set the apps base domain to the zone. New apps then get a name such as `photos.home.arpa` without any more steps.

Names you chose are written on their own: `<app>` under the apps base domain, and the dashboard domain. Any other app domain waits as pending until an account with the root ability presses **Check now** and confirms it, because everyone who can deploy an app can pick its domain. The approval is for that app only. The names `wpad` and `isatap` always need this confirmation, because devices look them up on their own to find a proxy or a tunnel.

On Technitium, a name outside every existing zone gets a small zone of its own, and the plan lists it first. Levelrail remembers the zones it made and deletes each one when it is empty. Levelrail never creates the zone you connected (such as `home.arpa` itself). To write that name, create the zone in Technitium.

Wildcard domains are skipped, because Pi-hole cannot hold them.

## Your own entries are safe

Levelrail keeps a list of the entries it created and only ever removes those. If a name already has an entry you made, it stays as it is and the card shows both values. The list is saved before a new entry is written, so an entry is not forgotten when the DNS server stops answering halfway.

## HTTPS

Names such as `home.arpa` are not public, so they get a certificate from this server's own certificate authority. Each device has to trust that authority before HTTPS works without a warning. See [domain certificates](/domain-certificates).

## Disconnect

**Disconnect** shows the entries it will remove, removes them, and deletes the credential. If the DNS server is gone for good or refuses a removal, **Forget the server without cleaning up** (CLI: `disconnect --force`) drops the connection and lists the entries and zones that stay on it.

## Settings

| Setting | Default | What it does |
| --- | --- | --- |
| `networking.lan_dns_allow_private` | `false` | Allow a DNS server on a private or loopback address |
| `networking.lan_dns_sync_interval` | `1m` | How often names are compared |
| `networking.lan_dns_max_backoff` | `30m` | Longest wait between tries after failures |
| `networking.lan_dns_requests_per_minute` | `12` | How many connect, sync and disconnect requests may reach the DNS server each minute |

They apply without a restart. Turning `networking.lan_dns_allow_private` off stops the next request to a private address.
