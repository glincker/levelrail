---
title: "Connect a domain to your app"
sidebarTitle: "Domain setup stepper"
description: The four-step guide on the app Domains tab that adds a domain, shows the DNS records, watches DNS resolve and reports the certificate.
"og:url": "https://docs.levelrail.com/domains"
---

Put your app on your own domain with HTTPS. The guided setup shows the exact DNS record to create, watches it resolve and reports the certificate.

## Before you start

- A running app with a port it listens on.
- A domain, and access to its DNS settings.
- Ports 80 and 443 reachable from the internet, so the certificate can be issued. See [Cloud firewall rules](/cloud-firewall-rules).
- Deploy access to the app. Read-only users can view the page but cannot change it.

## Add a domain with the guided setup

<Tabs>
<Tab title="Dashboard">

Open the app, go to **Domains** and choose **Guided setup**. Nothing is saved until the last step.

<Steps>
<Step title="Domain">

Type the hostname, for example `my-app.example.com`. The form offers the www or apex counterpart, and tells you when a wildcard needs a DNS provider.

</Step>
<Step title="DNS records">

Copy the A, AAAA or CNAME record shown and create it at your DNS provider. Pick your provider for a short hint.

</Step>
<Step title="Live check">

Expected and resolved values sit side by side and refresh automatically. Press **Re-check** to look again.

<Tip>
DNS changes usually show up within minutes but can take a few hours, depending on the record's TTL. You can leave the page open.
</Tip>

</Step>
<Step title="Certificate">

The certificate shows as pending, issued or failed. A failure comes with the reason and the next step.

</Step>
</Steps>

</Tab>
<Tab title="CLI">

Add the domain, create the DNS record it prints, then check it:

```bash
levelrail-cli apps domains add my-app my-app.example.com
levelrail-cli domains check my-app my-app.example.com
levelrail-cli domains doctor my-app my-app.example.com
```

`domains check` reports whether the name resolves to this server. `domains doctor` runs the dashboard's checks and names the next fix.

</Tab>
<Tab title="API">

`GET /api/v1/apps/{name}/domains/{domain}/check` returns the live DNS and routing state for one domain. Adding a domain through the API also returns [hints](#hints-when-you-add-a-domain).

</Tab>
</Tabs>

## What success looks like

- The live check shows the same expected and resolved values.
- The certificate is issued.
- `https://my-app.example.com` opens your app without a browser warning.

## Troubleshooting

| What you see | Cause | Fix |
| --- | --- | --- |
| **Not resolving** | The record is missing or still propagating | Compare the record at your provider, then press **Re-check** |
| DNS resolves to another address | The record points elsewhere | Change it to the value shown in the setup |
| Certificate fails | DNS, a closed port or a proxy can block issuance | Run `levelrail-cli domains diagnose my-app.example.com` |
| Certificate fails behind Cloudflare | The proxy answers in place of your server | Set the record to DNS only until the certificate is issued, see [Behind Cloudflare](/behind-cloudflare) |
| HTTPS works but requests fail | The saved port differs from the port the app listens on | Fix the port in the app's settings |

For anything else, [Diagnose a domain](/domain-diagnosis) runs the full checks and offers a fix for each problem.

## Watch the domain on the Domains page

**Domains** in the sidebar lists every domain routed to your apps, with its DNS state, certificate and expiry. Filter by **Needs attention**, **Not resolving** or **No certificate** to find what to fix.

With a Cloudflare account connected, a Source filter also lists zones that live in Cloudflare. Use **Attach to app** in a row's menu to open the guided setup with the hostname filled in, or **Open in Cloudflare hub** to manage the zone. "Showing saved Cloudflare data" means the list is older than the cache window.

## Hints when you add a domain

Adding a domain through the API or `apps domains add` returns a `hints` list with the DNS record to create and a port suggestion. The port comes from the running container or the image's `EXPOSE` line.

<Warning>
Hints do not change the saved port. If the container listens on a different port than the one saved, requests fail until the port matches. Fix the port in the app's settings.
</Warning>

## Check TLS on every domain

The TLS report is beta and has not been tested on a live server.

The **TLS report** card on the certificates page, or `levelrail-cli domains tls-report`, connects to the domains your apps own and grades each one as fail, warn, unknown or ok, worst first. Each issue comes with a fix.

- **Fail:** the certificate is expired or has under 7 days left, is self signed, or the domain accepts TLS 1.0 or 1.1.
- **Warn:** the certificate has under 21 days left, the chain is incomplete, TLS 1.3 is missing, or a TLS version below the ingress minimum is accepted.
- **Unknown:** the domain could not be reached.

One report covers up to 100 domains and counts the rest as skipped. Wildcard domains are left out. The API is `GET /api/v1/domains/tls-report`. A result is reused for `APP_DOMAIN_TLS_REPORT_CACHE_TTL` (default `1m`), so wait that long before you check a fix.

## Delete a domain

Deleting a domain from an app stops its traffic at once and drops its own settings (WAF and rate limit, own certificate, basic auth). If other hosts redirect to it, the confirmation lists them, because they will lead nowhere. It also says when that check could not run. Type the domain to confirm.

## Tuning

| Variable (dashboard build) | Default | Effect |
| --- | --- | --- |
| `VITE_DOMAIN_CHECK_POLL_MS` | 5000 | Time between automatic DNS checks |
| `VITE_DOMAIN_CHECK_MAX_POLLS` | 24 | Automatic checks before polling stops |

## Next steps

- [Go live checklist](/go-live): firewall, DNS, certificate and a final HTTPS check, in order.
- [Domains and ingress](/domains-and-ingress): routing, TLS and redirects for every domain.
- [Certificates and wildcard domains](/domain-certificates): trusted certificates and DNS-01 wildcards.
- [DNS zones and records](/dns-zones): check nameserver delegation at a connected DNS provider.
- [Move every app to a new domain](move-to-a-new-domain.md): switch all apps at once.
- [CLI reference](/cli-reference): every `apps domains` and `domains` command.
