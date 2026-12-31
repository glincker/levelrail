---
title: "Domains and ingress"
icon: "/assets/icons/globe-hemisphere-west.svg"
sidebarTitle: "Add a domain and HTTPS"
description: Automatic TLS, domain routing, WAF, rate limiting, and redirects, all embedded in the control plane, with no separate proxy to manage.
"og:image": "https://docs.levelrail.com/public/og/domains-and-ingress.png"
"twitter:image": "https://docs.levelrail.com/public/og/domains-and-ingress.png"
"og:url": "https://docs.levelrail.com/domains-and-ingress"
---

<div className="flex flex-wrap items-center gap-2 not-prose"><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/caddy/default.svg" alt="Caddy" title="Caddy" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/letsencrypt/default.svg" alt="Let's Encrypt" title="Let's Encrypt" width="24" height="24" /></span><span className="inline-flex h-9 w-9 items-center justify-center rounded-lg bg-white p-1.5 ring-1 ring-black/10"><img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cloudflare/default.svg" alt="Cloudflare" title="Cloudflare" width="24" height="24" /></span></div>

<img src="/assets/screenshots/ingress-settings-light.png" alt="Ingress settings with the primary domain and Let's Encrypt certificate issuing" className="block dark:hidden" /><img src="/assets/screenshots/ingress-settings.png" alt="Ingress settings with the primary domain and Let's Encrypt certificate issuing" className="hidden dark:block" />

Put an app on your own domain with HTTPS, redirects and access controls. No separate proxy to install. The shortest path:

1. Create a DNS `A` record that points your domain at the server.
2. Open ports 80 and 443.
3. Add the domain to your app and check it:

```bash
levelrail-cli apps domains add my-app my-app.example.com
levelrail-cli domains doctor my-app my-app.example.com
```

In the dashboard, open the app's **Domains** tab and add the domain there. A domain's page shows the server that answers on ports 80 and 443 and the path to the app. When the app runs on another server, both are named. For a trusted certificate, see [Certificates](/domain-certificates). With no domain at all, use [one-click HTTPS on sslip.io](#zero-dns-setup-sslipio-hostnames-and-one-click-https).

<Accordion title="How ingress is built">

Ingress needs no install. The control plane embeds [Caddy](https://caddyserver.com/) as a Go library (`internal/ingress`) and drives it through its admin API, generating config from the app specs the reconciler already knows about. There is no Caddyfile, no `caddy` binary and no separate proxy container, so ingress config cannot drift from desired state. The reasoning is in [ADR 005](https://github.com/glincker/levelrail/blob/main/adr/005-caddy-embedded-ingress.md) and the [comparison](/comparison).

</Accordion>

## Start here

Pick the page for the job you have now.

| Job | Page |
| --- | --- |
| Walk one app and domain through firewall, DNS, certificate and a final HTTPS check | [Go live checklist](/go-live) |
| Step through domain, DNS record, port and certificate in the dashboard | [Domain setup stepper](/domains) |
| Create and edit DNS records at your provider from Levelrail | [DNS zones and records](/dns-zones) |
| Find out why a domain does not load | [Diagnose a domain](/domain-diagnosis) |
| Everything else about routing, TLS and edge controls | This page, using the rows below |
| Put an app on a domain | [Walkthrough: your first domain](#walkthrough-your-first-domain) |
| Get HTTPS with no DNS at all | [Zero DNS setup](#zero-dns-setup-sslipio-hostnames-and-one-click-https) |
| Have Levelrail create DNS records | [Add a domain and go live](#add-a-domain-and-go-live) |
| Fix a certificate that will not issue | [TLS](/domain-certificates#tls-whats-actually-shipped-today) and [Domain doctor](/domain-routing#domain-doctor) |
| Block, throttle, redirect or gate traffic | [WAF](/domain-edge-controls#opt-in-waf-and-rate-limiting), [Auth gate](/domain-edge-controls#auth-gate-forward-auth), [Redirects](/domain-edge-controls#domain-redirects) |
| Tune timeouts, client IPs, failover | [Edge limits](/domain-routing#edge-limits-client-ips-and-failover) |
| Open ports or change listen addresses | [Firewall](#firewall-ports-80-and-443) |

## Walkthrough: your first domain

This assumes the control plane is running and an app is deployed (see [Getting started](/getting-started)).

<Steps>
<Step title="Point DNS at your server">

Create an A record (AAAA for IPv6) for the domain pointing at the server's public IP, then check it from a machine outside your network:

```bash
dig +short my-app.example.com
levelrail-cli domains check my-app my-app.example.com
```

`domains check` reports whether the domain currently resolves to this control plane's advertised address.

The check asks three groups and shows each answer with its TTL: the zone's own (authoritative) name servers, public resolvers (`APP_DNS_PUBLIC_RESOLVERS`, a comma separated list, default 1.1.1.1, 8.8.8.8 and 9.9.9.9) and this server's resolver. The authoritative answer decides: when those servers already return this server's address the verdict is `dns_ready` and onboarding, the live probe and certificate issuance continue even if this server's own resolver still caches an old answer. In that case the card shows when that cache should expire and, on hosts running systemd-resolved, the `resolvectl flush-caches` command to run yourself (the control plane never runs it). If the old record was a Cloudflare proxy, the card says so. After the wait budget (runtime setting `domains.dns_wait_budget`, default 10 minutes) the card stops saying nothing is wrong and lists concrete checks: the right zone, an AAAA record elsewhere, a flattened CNAME and a different authoritative DNS provider.

</Step>
<Step title="Add the domain to your app">

<Tabs>
<Tab title="Dashboard">

Open the app's **Domains** tab and add the domain inline. No redeploy is needed.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps domains add my-app my-app.example.com
levelrail-cli apps domains remove my-app my-app.example.com
levelrail-cli domains list
```

</Tab>
<Tab title="app.yaml">

```yaml
version: 1
services:
  web:
    build:
      type: dockerfile
    domains:
      - my-app.example.com
    port: 3000
```

Redeploy after editing. Each domain can be claimed by only one service across your whole spec (see [App spec reference](/app-spec-reference)).

</Tab>
</Tabs>

</Step>
<Step title="Open ports 80 and 443">

Open them in your cloud firewall, `ufw` or `iptables`, or re-run the installer with `LEVELRAIL_CONFIGURE_UFW=1 ./install.sh`. See [Firewall](#firewall-ports-80-and-443).

</Step>
<Step title="Get a trusted certificate">

By default the domain is served over HTTPS with a self-signed certificate, so browsers warn. For a trusted one, enable real ACME (see [TLS](/domain-certificates#tls-whats-actually-shipped-today)) and follow the [ACME verification runbook](/acme-verification-runbook).

</Step>
<Step title="Test it">

```bash
curl -v https://my-app.example.com
levelrail-cli domains doctor my-app my-app.example.com
```

</Step>
</Steps>

<Note>
**Infrastructure > Domains** lists every domain across every app with its certificate status, plus read-only badges for WAF, redirect, maintenance mode and basic auth. Edit those settings on the owning app's Domains tab.
</Note>

<img src="/assets/screenshots/domains-list-light.png" alt="Levelrail Domains page with the platform ingress settings: primary domain, ACME certificates, and HSTS" className="block dark:hidden" />
<img src="/assets/screenshots/domains-list.png" alt="Levelrail Domains page with the platform ingress settings: primary domain, ACME certificates, and HSTS" className="hidden dark:block" />

## Set up DNS and your domain

### Setting up DNS

Create an **A record** (or AAAA for IPv6) pointing at your server's public IP address, as in step 1 of the walkthrough. Once it resolves and the app is deployed, Caddy starts routing and issuing certificates (depending on your [TLS configuration](/domain-certificates#tls-whats-actually-shipped-today)) with no manual reload. DNS changes usually appear within minutes but can take a few hours depending on the record's TTL.

### Guided setup: domain, DNS, port, certificate

The **Guided setup** button on an app's Domains tab walks one domain through four checks before anything is saved:

1. **Domain.** Pick the environment it belongs to, and optionally route the `www` or apex twin with a redirect to the one you typed.
2. **DNS record.** The exact A, AAAA or CNAME record to add, re-checked live.
3. **Container port.** Whether the running container really listens on the app's port. This reads the container's socket table, so it needs exec access enabled for the app; without it the step says it could not verify.
4. **Certificate.** Which challenge applies. HTTP-01 needs the internet to reach port 80 on this server, and non-wildcard hosts use it by default. DNS-01 is used for wildcard hosts, and for single hosts only when you turn on the runtime setting `ingress.dns01_all_hosts` (see below) or switch one domain to it during a cutover. It needs a connected DNS provider: Cloudflare, Route53 or Google Cloud DNS, checked in that order. Without a provider, a non-wildcard host on a private (LAN, NAT, NAS) address cannot get a trusted certificate from ACME. The step says which provider is connected, or none, and where to connect one. Without one, use a wildcard host (which also needs a provider), a tunnel, or an uploaded certificate. Enabling `ingress.dns01_all_hosts` is refused while no provider is connected, and DNS-01 for single hosts is not yet verified against a real CA.

When a certificate request fails, the dashboard shows the certificate authority's own error next to the one step that usually fixes it: open ports 80 and 443, fix the DNS record, wait out a rate limit, or correct a CAA record. The same reason appears on the Domains list and in `domains check`.

```bash
levelrail-cli domains check <app> <domain>   # DNS, challenge, DNS-01 provider, last CA error
levelrail-cli domains connectivity           # do ports 80 and 443 answer here, is the address private
```

`domains connectivity` dials this server's advertised address from the control plane. It cannot prove a port is open to the whole internet, but a private address is decisive: HTTP-01 cannot work there.

### The dashboard's own domain

**Infrastructure > Domains** sets the control plane's own `primary_domain`, the one the dashboard itself is reachable at, separate from any app's `domains:`. Give it a dedicated subdomain such as `console.example.com` or `panel.example.com` rather than reusing one an app already serves.

Setting the primary domain to a domain an app already owns is rejected with a `409` naming the conflicting app.

## Zero DNS setup: sslip.io hostnames and one-click HTTPS

[sslip.io](https://sslip.io) is a public DNS service that resolves any dash-encoded IP straight to that IP, so `134-209-118-96.sslip.io` is `134.209.118.96` with no record to create and nothing to wait for. A fresh install uses it to get working HTTPS URLs with no DNS setup at all.

### One-click HTTPS for the dashboard

The Domains page opens with an **Enable HTTPS** card (the first-run screen shows the same card first). The contact email is prefilled from your admin account and can be edited, so one click is enough. The control plane:

1. sets the dashboard's primary domain to `<dashed-ip>.sslip.io`,
2. turns on real ACME issuance and asks Let's Encrypt for a certificate over the HTTP-01 challenge,
3. shows `pending`, then `issued` with the issuer and expiry, and
4. once you are looking at the dashboard on that https address, saves it as the dashboard URL (sign-in over plain HTTP is then refused).

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli settings ingress https enable --wait 2m
levelrail-cli settings ingress https status
```

Add `--staging` to use the Let's Encrypt staging CA while debugging.

</Tab>
<Tab title="API">

```text
GET  /api/v1/settings/ingress/https
POST /api/v1/settings/ingress/https
```

</Tab>
</Tabs>

The contact email is checked before anything is saved: it must be a plain address on a real domain, and `example.com`, `.test`, `.invalid`, `.localhost` and similar reserved names are rejected because Let's Encrypt refuses them. The same applies to the primary domain when real ACME is on.

Ports 80 and 443 must be reachable from the internet. If issuance fails for any reason, the site keeps answering over HTTPS with a certificate signed by the platform's own CA instead of dropping the handshake, and the card shows the certificate authority's error with a hint:

| Hint | Meaning |
|---|---|
| `unreachable` | Let's Encrypt could not connect to port 80. Open 80 and 443 in the host firewall (`ufw allow 80,443/tcp`) and in your cloud provider's security group. |
| `rate_limited` | Let's Encrypt is throttling the hostname. Wait, and use staging while debugging. |
| `dns` | The hostname did not resolve to this server. Check the detected public address. |
| `caa` | A CAA record forbids Let's Encrypt from issuing for the hostname. |

The public CA is retried each time the fallback certificate renews, every `APP_INGRESS_FALLBACK_CERT_LIFETIME` (default `6h`), and immediately when you run the enable command again with a corrected email.

<Accordion title="Staging, rate limits and switching CA">

Tick "Test with Let's Encrypt staging first" (or pass `--staging`) to use the staging CA: certificates are not browser trusted, but there are no meaningful limits. Production enable attempts are capped at 5 per hour per control plane (runtime setting `domains.https_attempts_per_hour`, 1 to 100, applies live) so a misconfiguration cannot burn Let's Encrypt's failed-validation limit; staging is never capped.

| Variable | Effect |
|---|---|
| `APP_ACME_STAGING=true` | Makes staging the default CA. |
| `APP_ACME_DIRECTORY_URL` | Points at any other RFC 8555 CA. |
| `APP_ACME_MAX_ATTEMPTS_PER_HOUR` | Seeds `domains.https_attempts_per_hour` (default 5). |
| `APP_ACME_PENDING_TIMEOUT` | A request that never settles is reported as failed after this long (default 2 minutes). |

Switching CA (staging to production, or from the internal issuer to ACME) drops the certificates stored for the previous issuer so they are re-issued. Without this, Caddy keeps serving the old still-valid certificate and never asks the new CA.

</Accordion>

### The server's public address

At first start the control plane works out its own public IP, in this order:

The HTTPS card, the DNS checks and the record hints read the address live: `APP_PUBLIC_HOST`, else the address saved on the **Server address** card, else detection. Behind NAT (including cloud 1:1 NAT) the automatic IP name is still offered, but it only works if ports 80 and 443 reach this server. A [Cloudflare Tunnel](/cloudflare-tunnel) is the alternative.

1. `APP_PUBLIC_HOST`, if set (an IP, or a hostname if you only need it for DNS checks). This always wins.
2. Otherwise it asks public what-is-my-IP services (`api.ipify.org`, `icanhazip.com`, `ifconfig.me`) and takes the first public answer. Private, loopback and link-local answers are ignored.

The Domains page shows the address and how it was found (`from APP_PUBLIC_HOST`, `detected`, `detection disabled`, `not found`), and `levelrail-cli settings ingress get` prints it as `public_host`.

| Variable | Default | Effect |
|---|---|---|
| `APP_PUBLIC_HOST` | unset | Override the public address. |
| `APP_PUBLIC_IP_DETECT` | on | Set to `off` to never call the outside services (air-gapped or privacy sensitive installs). |
| `APP_PUBLIC_IP_PROBE_URLS` | the three above | Comma separated list of URLs that return the caller's IP as plain text. |
| `APP_PUBLIC_IP_PROBE_TIMEOUT` | `4s` | Overall budget for detection at startup. |

<Warning>
If the server is behind NAT or a [load balancer](/load-balancing), detection finds the wrong address. Set `APP_PUBLIC_HOST` to the address that actually reaches ports 80 and 443 on this box.
</Warning>

### Automatic hostnames for apps

Every app deployed without `domains:` gets:

```text
https://<app-name>.<dashed-ip>.sslip.io
```

It is routed by the same ingress and gets the same TLS treatment as any other domain: a Let's Encrypt certificate once ACME is enabled (the Enable HTTPS card turns it on for every host), Caddy's internal issuer before that.

- It appears on the app's **Network** tab, in `levelrail-cli apps network <name>`, in `levelrail-cli domains list` (source `automatic`) and in `GET /api/v1/domains` (`"automatic": true`).
- It disappears the moment you add a real domain. A configured domain always wins.
- It is generated each pass and never stored on the app, so per-domain features (basic auth, WAF, BYO certificate, maintenance mode) do not apply to it. Add a real domain for those.
- Toggle it per server (not per app) with the **Automatic app hostnames** setting on the Domains page, or `levelrail-cli settings ingress set --fallback-domains=false`. It is not a runtime setting, so `settings runtime set ingress.fallback_domains` answers unknown setting and points here.
- It needs a public IPv4 address (detected or `APP_PUBLIC_HOST`). With a private address, a hostname, or detection turned off there is nothing to build, and the Network tab says so.

The automatic hostname is a test address, and the dashboard labels it as one. It was verified with real Let's Encrypt issuance on a public server (2026-10-05, again on 1.5.15). It depends on a free public wildcard DNS service, so it is not recommended for production traffic. Use your own domain for production.

- It works only while your resolver answers for sslip.io. Some routers and DNS filters block it or drop private-looking answers (DNS rebind protection). Run `dig <name>` before assuming the app is down.
- sslip.io maps a name to an IP, never to a port. When ingress cannot own 80 and 443 and listens on fallback ports such as 8081 and 8443, the URL carries the port (`https://<name>:8443`). The dashboard, CLI and API print it that way.

Choose the wildcard-DNS provider under Settings, Domains (default for every app) or on an app's Domains tab (override). The options are sslip.io, nip.io, traefik.me (IPv4 only), or **Custom base domain**: your own wildcard such as `apps.example.com` pointing at this server, which names apps `<app>.apps.example.com`.

Changing the provider re-derives the hostname and updates the route with no downtime. The old hostname stops working. **Test resolution** resolves a sample hostname and reports ok, wrong IP or not resolving, with a one-click switch to another provider or your own domain. From the CLI: `levelrail-cli domains provider get|set|test [--app <app>]`. Per-app hostnames on a free provider get the internal issuer or plain HTTP only, never a shared private key. The dashboard's own one-click HTTPS is different: see [Zero DNS setup](#zero-dns-setup-sslipio-hostnames-and-one-click-https).

A request that matches no app, or an app with no healthy replica, gets a small "No app is serving this address" page (plain text for non-browser clients) with the original 404 or 503 status.

This page is served on port 80 as well, without any certificate: an unknown or unserved host that holds no certificate is not redirected, it gets the same page. A host you attached is different: with the HTTP redirect on (below) it answers plain HTTP with `308` to HTTPS even before its certificate is issued, because issuance starts on the first HTTPS request. With `ingress.diagnostic_show_state` off, every unknown or unserved host gets the generic 404. With it on, hosts the control plane knows get their state (not attached, building, stopped, starting, unhealthy) with a 503, and unknown hosts still get the generic 404.

On port 443 a host with no certificate and no route cannot be answered at all: the TLS handshake fails before any page can be sent, so browsers show a certificate error instead of this page. Certificates are only requested for hosts you attach, so an unknown name never gets one. For a host that is attached but has no healthy app, the handshake succeeds and the page appears.

### HTTP redirects to HTTPS

When the control plane can bind the HTTP ingress port (port 80 as root, the installer's default), every routed host answers plain HTTP with a `308` redirect to the same URL over HTTPS, and Let's Encrypt's HTTP-01 challenge is served on the same listener. A non-root development run that cannot bind port 80 skips the redirect and logs why. `APP_INGRESS_HTTP_REDIRECT=true|false` forces the choice instead of auto detecting.

## Add a domain and go live

With a DNS provider connected, adding a domain does the rest: Levelrail creates the DNS record, waits for it to propagate, checks the certificate and confirms the site answers, then gives you one link.

<Steps>
<Step title="Connect a DNS provider once">

Connect Cloudflare or Route53 (see [Wildcard domains: DNS-01 providers](/domain-certificates#wildcard-domains-dns-01-providers)). The same credential is used for records.

</Step>
<Step title="Add the domain">

From the dashboard (**Domains**, **Add domains**), with the CLI, or with `PATCH /api/v1/apps/{name}/domains`:

```bash
levelrail-cli apps domains add my-app app.example.com --wait
levelrail-cli apps domains add my-app app.example.com --dns preview   # show the record, change nothing
levelrail-cli domains go-live my-app app.example.com --wait --timeout 5m
```

`--wait` prints each step as it happens and exits non-zero when the domain is not live within `--timeout`.

</Step>
</Steps>

### What gets created

- An `A` record to this server's public IPv4 address (an `AAAA` record on an IPv6-only host), or a `CNAME` to the target set with `settings ingress set --dns-cname-target`. A CNAME at a zone apex is only created at Cloudflare, which flattens it.
- An identical record already in place is left as it is. A **different** `A`, `AAAA` or `CNAME` at the same name is reported as a conflict and not overwritten, unless you pass `--replace` (`replace: true`). Other record types such as `TXT` and `MX` are never touched.
- The TTL is the provider's automatic one unless you set `--dns-ttl`. Cloudflare's proxy is off unless you set `--dns-proxied`; when on, set the zone's SSL/TLS mode to Full (strict).
- Removing a domain keeps its record unless you pass `--remove-dns`. Only records Levelrail created are ever removed, and only when their value still matches.

### Token scopes

| Provider | Needed |
| --- | --- |
| Cloudflare | An API token with `Zone:DNS:Edit` and `Zone:Zone:Read` on the zones you use. Read is how the zone for a domain is found. |
| Route53 | `route53:ListHostedZones`, `route53:GetHostedZone`, `route53:ListResourceRecordSets` and `route53:ChangeResourceRecordSets`. Add `route53:GetChange` to wait for a change to propagate. |

Creating or changing a record needs the root ability. Every record write is recorded in the audit log as `dns_record.create`, `dns_record.update` or `dns_record.delete`.

### Apps base domain

Set a base domain such as `apps.example.com` and every new app created without a domain gets `<app>.apps.example.com`, with its record created, instead of the sslip.io address.

```bash
levelrail-cli settings ingress set --apps-base-domain apps.example.com
levelrail-cli domains backfill-base-domain            # dry run for existing apps
levelrail-cli domains backfill-base-domain --confirm
```

The base domain must sit inside a zone your provider manages; the dashboard shows whether the zone was found as you type. Existing apps keep their address until you run the backfill.

### The automation policy

`GET/PUT /api/v1/settings/domain-automation` (or **Domains**, **Platform settings**, **Domain automation**, or `levelrail-cli settings domain-automation get|set`) controls what runs on a new domain:

| Key | Default | Effect |
| --- | --- | --- |
| `auto_dns` | on when a provider is connected | Create the DNS record. |
| `auto_proxy_route` | on when the proxy integration is enabled | Wait for the managed proxy route. |
| `force_https` | on | Force HTTPS once a certificate is ready, where this server supports it. |
| `www_policy` | `off` | `redirect_to_apex` or `redirect_to_www` also attaches the partner host, its record and a 301 redirect. |
| `attach_www_counterpart` | off | Attach `www.example.com` with `example.com` and the reverse, without a redirect. |
| `wildcard_for_base_domain` | off | One `*.<base>` record covers every app under the base domain. |
| `verify_after` | on | Probe propagation, certificate and HTTP and report each step. |

A request can override any key with an `automation` object. `POST /api/v1/apps/{name}/domains/go-live/plan` is the dry run: it returns the planned steps and changes nothing, plus a `plan_hash` for each plan. The run (`POST /api/v1/apps/{name}/domains/{domain}/go-live`) must send that `plan_hash`, so you apply the plan you reviewed. A run without one is refused with `plan_hash_required`: update older command line tools, or use the dashboard. Each run is kept in the automation history with a one-step **Undo** that removes only what that run created (`levelrail-cli domains go-live runs`, `domains go-live undo <id>`). Steps the server cannot do are reported as `skipped` and the rest still completes.

## Firewall: ports 80 and 443

Public traffic and ACME's HTTP-01 challenge need your server reachable from the internet on **ports 80 and 443**. Port 80 is also how Let's Encrypt validates domain ownership. If it is blocked, issuance fails even if everything else is configured correctly.

Common blockers, all of which look fine from the server itself: a cloud provider firewall or security group, a home router with no port forwarding, and `ufw` in default-deny state.

### Automatic firewall setup

`install.sh` has an opt-in flag:

```bash
LEVELRAIL_CONFIGURE_UFW=1 ./install.sh
```

It allows SSH, opens `80/tcp`, `443/tcp` and `443/udp` (HTTP/3), and enables `ufw` if it is not already active. If `ufw` was already active, it only adds the rules. Without the flag, open these ports yourself via your cloud firewall, `ufw` or `iptables`.

### Running on non-default ports

If port 443 (or 80) is already taken on the host, most often by a second control-plane instance, set the ingress listen addresses instead of fighting over the defaults:

```bash
APP_INGRESS_HTTPS_ADDR=:8443 \
APP_INGRESS_HTTP_ADDR=:8080 \
./levelrail
```

- `APP_INGRESS_HTTPS_ADDR` (default `:443`): the embedded Caddy ingress's HTTPS listener.
- `APP_INGRESS_HTTP_ADDR` (default `:80`): the plain HTTP listener. It redirects to HTTPS (see [HTTP redirects to HTTPS](#http-redirects-to-https)) and serves the HTTP-01 challenge.

`GET /api/v1/system/doctor`'s port checks follow whatever you set here, so a second instance on `:8443`/`:8080` reports those ports as owned and available, not `:443`/`:80`.

## Troubleshooting

For a domain that does not load, start with [Diagnose a domain](/domain-diagnosis). It runs the checks and gives a fix for each result. The entries below cover errors you may see while setting up.

<AccordionGroup>
<Accordion title="If this fails">

| Error or symptom | Where you see it | Fix |
| --- | --- | --- |
| `domain "shop.example.com" is already in use by "api"; remove it there first, or pick another domain` (409) | `apps domains add`, the Domains tab | A hostname belongs to one app. Remove it from that app first, or use another hostname. If you cannot read the owning app, the message says `another app` instead of its name. |
| `this server's public address is unknown; save it on the Server address card on the Domains page` | Domain doctor, go-live | Save the address that reaches ports 80 and 443 on the **Server address** card. No restart is needed. |
| `sign-in over plain HTTP is disabled on this instance; sign in at https://...` | Sign-in page | Open the `https://` dashboard URL in the message. If you already are on it, check the warn log line `refused sign-in over plain HTTP` (peer, forwarded proto, reason) and the Doctor row "Ingress peer address". |
| Hint `unreachable`, `rate_limited`, `dns` or `caa` | Enable HTTPS card | See the [hint table](#one-click-https-for-the-dashboard) above. |
| `external_reachability_80` warning | `levelrail-cli doctor` | The check dials the server's own public address from the server. A router without hairpin support can fail it. Test from outside the network. |
| `all predefined address pools have been fully subnetted` | Deploy fails | Docker is out of network subnets. See [App network pool](/troubleshooting#app-network-pool). |

</Accordion>
<Accordion title="Browser shows a security warning about the certificate">

Browsers warn when the certificate is self-signed or expired, or when the domain name in the certificate does not match the one you visited.

Likely cause: ACME TLS is not enabled, or the certificate is still being issued after you added the domain.

How to confirm: visit the domain in a browser and check the certificate details (usually by clicking the lock icon), or run `levelrail-cli domains doctor <app> <domain>` to see the certificate status.

Fix: open the **Enable HTTPS** card on the Domains page (or run `levelrail-cli settings ingress https enable --wait 2m`), then follow the [ACME verification runbook](/acme-verification-runbook). Certificates take a few seconds to issue.

</Accordion>
<Accordion title="The domain is added but requests get connection refused">

The domain resolves to the server, but incoming traffic does not reach the control plane.

Likely cause: ports 80 and/or 443 are blocked by a firewall, or something else on the server is already using those ports.

How to confirm: run `levelrail-cli domains doctor <app> <domain>` to check port reachability, or try `curl -v http://<domain>` from outside the network to see the actual error. Also check `sudo ss -tlnp | grep -E ':80 |:443 '` to see what owns the ports.

Fix: open ports 80 and 443 in your cloud firewall, or in the host firewall with `sudo ufw allow 80,443/tcp`. If another process already owns them, either stop it or run `install.sh upgrade --coexist` to move ingress to different ports and keep it behind your existing proxy.

</Accordion>
<Accordion title="Requests time out or return 502 gateway errors">

Traffic reaches the control plane but the app container is not responding.

Likely cause: the app is not running, the container is not healthy, or it is not listening on the port declared in the app spec.

How to confirm: open the app's dashboard page (Apps > &lt;app&gt;) and check the Status section. If it shows Running, run `levelrail-cli apps status <app>` to see the container status and any readiness or liveness probe failures. Also check the app's logs (Apps > &lt;app&gt; > Logs).

Fix: if the app is not running, deploy it again. If it is running but unhealthy, check the logs for startup errors, then fix the app code or configuration and redeploy. Verify that the app actually listens on the port specified in `app.yaml` (default 3000).

</Accordion>
<Accordion title="A domain shows status 'waiting' and does not answer">

DNS is not resolving the domain to this server yet.

Likely cause: the DNS A record has not been created or propagated, or it points to the wrong IP address.

How to confirm: run `levelrail-cli domains check <app> <domain>` to see what the domain resolves to, or `dig <domain>` to inspect the DNS records directly.

Fix: create or update the A record at your registrar or DNS provider to point at the control plane's public IP address. The Domains page shows it, and `levelrail-cli settings ingress get --json | jq .public_host` prints it. DNS changes can take up to a few hours to propagate globally. Once it resolves, the domain status changes automatically.

</Accordion>
<Accordion title="Wildcard domain rules do not work">

A wildcard domain added to the app is not routing subdomains correctly.

Likely cause: the wildcard domain needs DNS-01 ACME, which requires DNS provider credentials. The system cannot issue a wildcard cert with HTTP-01.

How to confirm: check the DNS provider section of the Domains page, or run `levelrail-cli domains cloudflare-dns get` or `levelrail-cli domains route53-dns get`. Also see the domain's status on the Domains page to check if the certificate is issued.

Fix: connect a DNS provider (Cloudflare or Route53) on the Domains page, then check the domain's certificate status there.

Still stuck? Run `levelrail-cli domains doctor <app> <domain>` and attach its full JSON output to an issue on [GitHub](https://github.com/glincker/levelrail/issues), or check the [ACME verification runbook](/acme-verification-runbook).

</Accordion>
<Accordion title="A detached domain shows a bare proxy 503">

When a domain is detached, Levelrail removes its route file. A front proxy such as Traefik then answers hosts nothing claims with its own bare `no available server` 503. To land those hosts on the Levelrail diagnostic page instead, turn on the runtime setting `proxy.unrouted_to_levelrail` (environment seed `LEVELRAIL_PROXY_UNROUTED_TO_LEVELRAIL`, default off). Levelrail then writes `levelrail-managed-unrouted.yaml` with a catch-all router at priority -500, above the proxy's own catch-all and below every host router, so it never overrides another router. It supports the Traefik provider only; other providers are skipped and logged once.

Risk: the catch-all also receives hosts of other apps on the same front proxy, but only when they have no router at all. Hosts that have any router keep using it. Browsers that reach an unrouted host over HTTPS see the proxy's default certificate warning before the page.

The diagnostic page names the real cause (unattached, building, stopped, starting, no healthy replica) with the exact CLI command to fix it, and only names the app when the visitor's host is already attached to it. The state comes from an in-memory snapshot of your apps, domains, deploys and containers. A background loop rebuilds it every `ingress.diagnostic_cache_ttl_seconds` seconds (default 5, applied live), so a visitor request never queries the database.

How it is served: the ingress catch-all proxies to the control plane at `GET /internal/diagnostic`, adding the original host in a header the ingress sets itself and a per-process token. The endpoint answers 404 to anyone without the token, and ignores host or state headers a client sends. If the control plane cannot be reached, the ingress falls back to the static page baked into its config, which still shows the generic causes. The snapshot reports "starting" for a running container younger than `LEVELRAIL_INGRESS_DIAGNOSTIC_STARTING_SECONDS` (default 60).

</Accordion>
</AccordionGroup>

## More in this guide

<CardGroup cols={2}>
  <Card title="Certificates and wildcards" href="/domain-certificates">
    Trusted certificates, your own certificate, HSTS and wildcards.
  </Card>
  <Card title="Protect and shape traffic" href="/domain-edge-controls">
    WAF, rate limits, maintenance mode, redirects and sign-in.
  </Card>
  <Card title="Routing, failover and status" href="/domain-routing">
    Request flow, client IPs, failover, TCP streams and the doctor.
  </Card>
</CardGroup>

## Next steps

<CardGroup cols={2}>
<Card title="Domain traffic controls" href="/domain-traffic-controls">

Headers, path forwarders, country rules, caching and redirects per domain.

</Card>
<Card title="ACME verification runbook" href="/acme-verification-runbook">

Issue and verify a real Let's Encrypt certificate.

</Card>
<Card title="Load balancing" href="/load-balancing">

Balance traffic across an app's replicas.

</Card>
<Card title="App spec reference" href="/app-spec-reference">

Configure domains in `app.yaml`.

</Card>
<Card title="Multi-node" href="/multi-node">

How ingress reaches apps on worker nodes.

</Card>
<Card title="Standalone domains" href="/standalone-domains">

Proxy a domain to a port or URL with no app behind it.

</Card>
</CardGroup>

## Related

- [Firewall](/firewall) and [host firewall](/host-firewall)
- [Move a domain with no downtime](/move-a-domain-with-no-downtime)
- [Require an API key on a domain](/app-api-keys)

## Sections that moved {#sections-that-moved}

Older links to this page still work. Details now live here:

- <span id="access-log" /><span id="auth-gate-forward-auth" /><span id="built-in-sign-in-sso-for-apps" /><span id="configuration" /><span id="custom-error-pages" /><span id="domain-redirects" /><span id="hide-a-domain-from-search-engines" /><span id="maintenance-mode" /><span id="not-included-in-v1" /><span id="not-leaving-it-on" /><span id="opt-in-waf-and-rate-limiting" /><span id="proxy-tuning-per-domain" /><span id="rate-limiting-parameters" /><span id="redirect-status-codes" /><span id="request-limits-per-domain" /><span id="requirements" /><span id="settings" /><span id="sign-in-flow-step-by-step" /><span id="waf-modes-detect-or-block" /><span id="what-visitors-get-and-what-it-does-not-do" /><span id="worked-example" />[Protect and shape traffic](/domain-edge-controls)
- <span id="activity" /><span id="concurrent-requests-and-body-read-time" /><span id="connect-with-your-dns-provider-domain-connect" /><span id="domain-doctor" /><span id="domains-without-an-app" /><span id="edge-limits-client-ips-and-failover" /><span id="every-check-the-doctor-runs" /><span id="example-response" /><span id="health-summary" /><span id="how-domain-routing-actually-works" /><span id="managing-dns-records-from-the-dashboard" /><span id="one-app-one-domain-set-per-environment" /><span id="raw-tcp-streams-forwarding-a-non-http-port" /><span id="reachable-links-health-summary-and-the-domain-doctor" /><span id="reachable_url-the-link-that-actually-works" /><span id="real-client-ips-behind-a-cdn-or-proxy" /><span id="running-behind-a-tls-proxy" /><span id="socket-activation-trade-offs" /><span id="surviving-a-control-plane-restart" /><span id="traffic-routing-status-for-every-domain-at-a-glance" /><span id="unmatched-hosts-and-the-bare-server-address" /><span id="when-a-backend-is-down" />[Routing, failover and status](/domain-routing)
- <span id="bring-your-own-certificate" /><span id="cloudflare" /><span id="default-self-signed-certificates" /><span id="dns-01-for-single-hosts" /><span id="domains-that-are-dropped-or-downgraded" /><span id="get-a-real-certificate-in-one-step" /><span id="godaddy-dns" /><span id="google-cloud-dns" /><span id="hsts-http-strict-transport-security" /><span id="namecheap-dns" /><span id="real-public-acme-lets-encrypt-or-rfc-8555-ca" /><span id="route53" /><span id="tls-whats-actually-shipped-today" /><span id="where-to-see-certificate-status" /><span id="wildcard-domains-dns-01-providers" />[Certificates and wildcards](/domain-certificates)
