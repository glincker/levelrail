---
title: "Go live checklist"
icon: "/assets/icons/globe-hemisphere-west.svg"
sidebarTitle: "Go live on your domain"
description: One guided checklist from a running app to https on your own domain, with live status, one action per step, and a timeline of what happened.
"og:url": "https://docs.levelrail.com/go-live"
---

The **Go live** page of an app lists everything between "the app is running" and "`https://your-domain` serves it", in order. Each step shows a status, what it found in plain words, the evidence, and one button: a fix the control plane applies itself, a "Check again", or a link to the one thing you must do elsewhere. It refreshes on its own while you work through it and stops when the domain is live.

Open it from the success banner after a deploy, from the **Go live** tab of an app, from a domain's row on the Domains page, or from the doctor link in a domain diagnosis.

## The steps

| # | Step | Ok when | The button |
| --- | --- | --- | --- |
| 1 | App is running and healthy | The app is running and passes its readiness check | Link to the failing deploy's diagnosis |
| 2 | Reachable on its port | The app answers on its published port (a request from this server) | Open the automatic address, or choose a test port |
| 3 | Server firewall allows 80 and 443 | The host firewall allows both, is off, or does not exist | **Open ports 80 and 443** (auto fix) or the provider's steps |
| 4 | DNS points the domain here | The domain resolves to this server | **Create the record** when a DNS provider is connected, else **Copy the record** |
| 5 | Certificate is issued | A trusted certificate is in place | **Get a real certificate** (or **Try again**) |
| 6 | `https://domain` serves this app | A valid certificate and a response that matches the app | **Check again** |

A step that waits on something outside your control (DNS spreading, a certificate request) shows when it will look again. The summary badge on lists has five states: Not live, Waiting for DNS, Waiting for certificate, Live, Needs attention.

### 2. Reachable on its port

Every app has the automatic address (an `sslip.io` hostname served by the ingress). It is a test address that works only while your DNS resolver answers for sslip.io. When the app exposure feature is allowed for the app, the step also shows the direct `host:port` URL with a copy button. The direct port is plain HTTP and bypasses the domain's TLS, basic auth and sign-in gates: use it to check that the app runs, never as its public address. See [App ports and exposure](/app-exposure).

### 3. Server firewall

The checklist reads the host firewall (ufw, firewalld, nftables, iptables, in that order) and reports whether ports 80 and 443 accept traffic from anywhere. The fix opens exactly those two TCP ports and nothing else, with these rules:

- It shows the exact commands and the undo commands before it runs, and the result lists what was added. The fix needs the root ability, is recorded in the audit log (`host_firewall.web_ports_opened`) and in the fix attempt history, and is rate limited like other fixes.
- It only runs when the control plane runs as root directly on the host. Inside a container, or without root, the step becomes guided: you get the commands to run yourself.
- It never enables a disabled firewall. A firewall that is off or allows everything is reported as not blocking and left alone.
- It never edits or deletes an existing rule. An explicit deny rule for 80 or 443 is reported and left for you to remove.
- It fails closed: if the firewall cannot be read, is ambiguous (several nftables input chains that drop), or any command fails, nothing stays half applied. Commands already run are undone.
- iptables and nftables rules apply immediately but are lost on reboot unless you save your ruleset. The fix says so.

A firewall at your **cloud or VPS provider** (security groups, cloud firewalls) cannot be changed from here. The checklist detects the provider from the machine's DMI strings, or from the provider's link-local metadata service with a one second timeout, and shows the exact steps and ports for DigitalOcean, AWS, Google Cloud, Hetzner, Azure, Oracle Cloud, Vultr and Linode, with a link to the provider's documentation. The ports to open are TCP 80 and TCP 443 from anywhere (and `::/0` if the domain has an AAAA record). It is guidance only: nothing in the product changes a provider firewall today. If the host firewall is fine but port 80 does not answer on this server's address, the step turns red and puts the provider steps first.

### 4. DNS

The step lists the record to create, how far it has propagated, and when it will look again. A proxied Cloudflare record is flagged, because a proxy in front changes who answers the certificate challenge. See [DNS zones and records](/dns).

### 5. Certificate

This is the same flow as [Get a real certificate](/domains-and-ingress#tls-whats-actually-shipped-today): a preflight (DNS, port 80, CAA, contact email, rate limits), then the request. The checklist only ever asks for a real certificate. The staging authority is for rehearsal and is refused while a working certificate exists, so it is not offered here. While waiting, the plain-language reason for a CA failure is shown, and when Let's Encrypt asks you to wait, the time you can try again.

### 6. Live

An end-to-end check: this server connects to the domain's address, verifies the certificate chain for the domain against the system roots, requests the app's readiness path, and compares the answer with what the app returns directly (the status, then the body, then the content type and server header). A mismatch means another server or a default page is answering. When the app is on another node, or its port cannot be read, the check can only say that a valid certificate and a response exist, and says so.

The check runs **from the control plane host**. It cannot prove the wider internet can reach your server, and no third-party probing service is used. The proof of outside reachability is the certificate itself: Let's Encrypt only issues one after it reached the domain over port 80 from the internet.

## Timeline

Below the steps is a timeline for the domain: DNS detected, ports open, certificate requested, certificate issued, renewal scheduled, and every failure with its reason. Issue, request and failure times come from the certificate store and the CA's recorded errors. "DNS detected", "ports open" and "live" are the first time this process observed them, so they reset when the control plane restarts.

## From the terminal

```bash
levelrail-cli go-live my-app                     # domain defaults to the app's only domain
levelrail-cli go-live my-app app.example.com --wait --timeout 10m
levelrail-cli go-live my-app app.example.com --json
```

It prints every step with its status, why, the next action, and the fix commands with their undo. With `--wait` it polls and exits 7 until the domain is live or `--timeout` passes (default 5m); without it the exit code is 0 whatever the state. Apply the firewall fix with `levelrail-cli fixes apply host.firewall.open_web_ports`.

## API

| Route | Ability | What it does |
| --- | --- | --- |
| `GET /api/v1/apps/{name}/go-live/checklist?domain=` | read | The checklist, with live probes |
| `GET /api/v1/apps/{name}/go-live/stream?domain=` | read | Server-sent events: a `checklist` snapshot every few seconds, then `done` |
| `GET /api/v1/go-live/status` | read | One badge per domain from stored state only, cheap enough for lists |

Fixes use the existing routes: `POST /api/v1/fixes/{id}/apply` (root), `POST /api/v1/domains/{domain}/cert` (root) and the DNS record routes. The stream refreshes every `APP_GOLIVE_POLL_INTERVAL` (default 10s) for at most `APP_GOLIVE_STREAM_ROUNDS` rounds (default 60), and ends after two live snapshots in a row. `APP_GOLIVE_FIREWALL_TIMEOUT` (default 5s) bounds the firewall read.

## No domain yet: the dashboard on the server's IP

`ingress.ip_hosting` serves the dashboard over TLS on the server's own address. It is `off` unless you turn it on.

```bash
levelrail-cli settings runtime set ingress.ip_hosting lan --confirm-weakening
levelrail-cli settings ingress ca --out ca.crt
```

| Value | Addresses served | Certificate |
| --- | --- | --- |
| `public` | The public IPv4 address | This server's own authority. With ACME on, a certificate under the `ingress.ip_cert_profile` profile is requested first |
| `lan` | Private IPv4 addresses (`ingress.ip_lan_addresses`) | This server's own authority |
| `both` | Both of the above | As above |

The authority behind these certificates is made for IP hosting only. Its root carries X.509 name constraints that allow just the served addresses, so it cannot sign a certificate for a domain name or another address in a client that enforces constraints. Browsers warn until you trust that root, and the warning page cannot be used to check it. Fetch it over a channel you already trust: run `levelrail setup-token` (before the first account) or `levelrail-cli settings ingress ca --out ca.crt` on the server over SSH, copy the file to your machine, and check that its SHA-256 fingerprint matches the one printed on the server:

- macOS: `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ca.crt`
- Debian and Ubuntu: copy it to `/usr/local/share/ca-certificates/` and run `sudo update-ca-certificates`
- Windows (administrator): `certutil -addstore -f Root ca.crt`

When the served addresses change (a new public or LAN address, or a different mode) the server makes a new root with a new fingerprint. Fetch and trust it again, and remove the old one.

`lan` addresses answer only peers connecting from private or loopback addresses, judged by the connection itself and not by forwarded headers. Carrier-grade NAT space is not included. A router that rewrites the source address of outside traffic to a private one defeats this, so do not forward ports 80 and 443 that way. Automatic LAN address selection prefers the default route interface and picks nothing inside a container; list `ingress.ip_lan_addresses` there. With `both` behind 1:1 NAT, a client that sends no server name is matched by the local address first, so the public URL may present the LAN certificate.

Passkeys do not work on an IP address. `ingress.ip_hosting` routes only the dashboard there (see [One app on the server's IP](#one-app-on-the-servers-ip) for an app), and IPv6 is not covered. Behind carrier-grade NAT `public` serves nothing.

## One app on the server's IP

Every app already gets its own sslip.io name, so several apps work without this. To also have one app answer the bare IP and any hostname nothing else claims, set it as the default app. It is off unless you set it.

```
levelrail-cli settings ingress default-app set my-app --confirm-weakening
levelrail-cli settings ingress default-app
levelrail-cli settings ingress default-app clear
```

The change applies without a restart. If the ingress does not route the app, the previous value is restored and the command says why.

- Hostnames of the dashboard, other apps, static sites, the registry and the status page, and certificate challenge paths, are never answered by the default app.
- The access controls on the app's domains apply. An app with basic auth or a forward auth gate is served over HTTPS only. The built-in sign-in gate, maintenance mode, a sleeping app, and domains with differing access controls leave the default app unrouted.
- It cannot be combined with `ingress.ip_hosting`, which serves the dashboard on the same addresses.
- Plain HTTP works for the IP and any hostname. HTTPS works for the IP only, with a certificate from this server's own authority unless the certificate authority issues an IP certificate. Needs `APP_INGRESS_HTTP_REDIRECT` on or automatic with port 80 free.
- The ingress removes the dashboard's sign-in cookies (such as `session_token`) from requests to the default app and drops responses that set them, so the app cannot use cookies with those names there. Scripts in the app's pages can still set cookies for the address and send requests to a dashboard opened on another port of it, and a port published past the ingress still receives them. Give the dashboard a domain.
- A cache policy does not store responses for unmatched hostnames; they are counted as bypasses under the app's domain.
- Deleting the app turns the setting off, also when it came from `APP_INGRESS_DEFAULT_APP` (an empty value is saved). Resetting the setting later brings the environment value back, so remove the variable too.

## What has not been verified

Public IP certificates have not been issued by a real certificate authority yet. Only the server's own authority has been exercised, on a local machine, and the trust commands above have not been run on every system.

The firewall reader and the fixes are tested against recorded tool output and a fake command runner, not against real ufw, firewalld, nftables or iptables hosts. The provider detection and the provider steps and documentation links are tested against fake DMI and metadata responders, not against real cloud accounts. The certificate step uses the same issuance code as [Get a real certificate](/domains-and-ingress); a live Let's Encrypt run of the whole checklist has not been recorded.

## Next step

1. [First backup in 5 minutes](/backups-and-storage#first-backup-in-5-minutes), if you have not taken one yet.
2. [Domains and ingress](/domains-and-ingress): redirects, wildcard domains and certificate options.
