---
title: "Domain setup stepper"
description: The four-step guide on the app Domains tab that adds a domain, shows the DNS records, watches DNS resolve and reports the certificate.
"og:url": "https://docs.levelrail.com/domains"
---

The guided setup attaches your own domain to one app from the app's Domains tab. It shows the exact DNS record to create, watches DNS resolve and reports the certificate, so you do not have to work out each step yourself. It is the quickest route for a single app. For the whole picture (certificates, wildcard domains, redirects, the dashboard's own domain), read [Domains and ingress](/domains-and-ingress).

<Note>
Nothing is saved until the last step. Each step checks the real state of the domain, DNS and server first.
</Note>

## Prerequisites

- A running app with a port it listens on (see [Domains and ingress](/domains-and-ingress)).
- A domain you control, and access to its DNS settings at your registrar or DNS provider.
- Ports 80 and 443 reachable from the internet, so the certificate can be issued. See [Go live checklist](/go-live) for the firewall step.
- Deploy access to the app. Read-only users can view the page but cannot change it.

## Add a domain with the guided setup

<Tabs>
<Tab title="Dashboard">

Open the app, go to **Domains** and choose **Guided setup**.

<Steps>
<Step title="Domain">

Type the hostname. The form validates it, offers the www or apex counterpart, and warns when a wildcard needs a DNS provider.

</Step>
<Step title="DNS records">

The exact A, AAAA or CNAME values for this server appear, each with a Copy button. Pick Cloudflare, Route 53, Namecheap or Other for a short hint. The provider connected to this server is preselected.

</Step>
<Step title="Live check">

Expected and resolved values sit side by side and are polled automatically. Press **Re-check** to look again.

<Tip>
DNS changes usually show up within minutes but can take a few hours, depending on the record's TTL. You can leave the page open.
</Tip>

</Step>
<Step title="Certificate">

The certificate is pending, issued or failed. A failure shows the reason and the suggested next step, with a link to the app logs.

</Step>
</Steps>

</Tab>
<Tab title="CLI">

Adding a domain from the CLI also prints the DNS record to create. Check it and then diagnose it:

```bash
levelrail-cli apps domains add my-app my-app.example.com
levelrail-cli domains check my-app my-app.example.com
levelrail-cli domains doctor my-app my-app.example.com
```

`domains check` reports whether the name resolves to this server. `domains doctor` runs the same checks the dashboard shows and names the next fix.

</Tab>
<Tab title="API">

`GET /api/v1/apps/{name}/domains/{domain}/check` returns the live DNS and routing state for one domain. Adding a domain through the API or `apps domains add` also returns a `hints` list (see below), so a script can show the same record the dashboard shows.

</Tab>
</Tabs>

## The automatic address stays beside your domain

Adding a domain does not remove the app's automatic address. Both answer, and `apps urls` and the access card show the automatic one as a backup, so a DNS mistake does not leave the app unreachable.

The automatic address is withheld when serving it would get around a rule you set on a domain of the app: basic auth, a sign-in gate, WAF or rate limit, a traffic policy (IP or country rules, redirects, headers, forwarding), maintenance mode or a redirect. It is also withheld for apps behind a login gate or a reached spend cap, while a Cloudflare protection rollout covers a domain of the app, and when you turn automatic addresses off. Previews and branch deploys follow the app they were made from.

Apps that already had a domain before this was added stay on their own domains only. Turn the automatic address on for such an app with `apps auto-host <app> --on`, or off for any app with `--off`.

The body size and timeout limits of your domains also apply to the automatic address. With several domains, the strictest value is used.

Templates and compose stacks with no domain receive the automatic address as `SERVICE_URL_*` and `SERVICE_FQDN_*`, so apps such as n8n build webhook links that work from outside. Values you set yourself are kept.

## Watch the domain on the Domains page

The Domains page lists every domain routed to your apps. Its table shows the DNS state, the certificate and its expiry, and a filter by status with All, Needs attention, Not resolving and No certificate. Use it to see which domains still need a record or a certificate across all apps.

When a Cloudflare account is connected, a Source filter (All, Levelrail, Cloudflare) also lists zones that live in Cloudflare. Those rows carry a Cloudflare badge. The first load can answer before Cloudflare data is cached; the page shows "Loading Cloudflare data" and refreshes once. If the data is older than the cache window it shows "Showing saved Cloudflare data". A Cloudflare-only row has a menu with Attach to app, which opens the guided setup with the hostname filled in, and Open in Cloudflare hub. The same Source filter appears on the DNS records and certificates pages.

## Tuning

| Variable (dashboard build) | Default | Effect |
| --- | --- | --- |
| `VITE_DOMAIN_CHECK_POLL_MS` | 5000 | Time between automatic DNS checks |
| `VITE_DOMAIN_CHECK_MAX_POLLS` | 24 | Automatic checks before polling stops |

The stepper uses the existing domain, server-address and certificate status endpoints. It adds none.

## Delete a domain

Deleting a domain from an app stops its traffic at once and drops its own settings (WAF and rate limit, own certificate, basic auth). If other hosts redirect to it, the confirmation lists them, because they will lead nowhere. It also says when that check could not run. Type the domain to confirm.

## Hints when you add a domain

Adding a domain through the API or `apps domains add` also returns a `hints` list. Each entry holds a DNS preview and a port suggestion. If the domain does not point at this server yet, the hint names the record to add (type, name and value). The port hint names the container port found from the running container or the image's `EXPOSE` line, and the CLI prints it when it differs from the saved port. Hints never block the add and never change the saved port.

<Warning>
Hints do not change the saved port. If the container listens on a different port than the one saved, requests fail until the port matches. Fix the port in the app's settings.
</Warning>

## Troubleshooting

- DNS stays on "Not resolving": the record is missing or still propagating. Check it with `levelrail-cli domains check` and press Re-check.
- DNS resolves to another address: the record points elsewhere. Update it to this server's address.
- Certificate fails: the reason and next step appear in the stepper. If the domain is proxied by Cloudflare, turn the proxy to DNS only until the certificate is issued. See [Certificates and wildcard domains](/domain-certificates).
- Anything else: open [Diagnose a domain](/domain-diagnosis), which runs the full checks and offers a fix for each problem.

## Next steps

- [Move every app to a new domain](move-to-a-new-domain.md)
- [Go live checklist](/go-live): firewall, DNS, certificate and a final HTTPS check, in order.
- [Domains and ingress](/domains-and-ingress): routing, TLS and redirects for every domain.
- [DNS zones and records](/dns-zones): check nameserver delegation at a connected DNS provider.
- [Certificates and wildcard domains](/domain-certificates): trusted certificates and DNS-01 wildcards.
- [Diagnose a domain](/domain-diagnosis): why a domain does not load, with a fix for each problem.
- [CLI reference](/cli-reference): every `apps domains` and `domains` command.
