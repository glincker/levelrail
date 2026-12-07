---
title: "How to add a domain with HTTPS to Levelrail"
sidebarTitle: "Add a domain with HTTPS"
description: "Point your own domain at a Levelrail server, add it to an app and get a free HTTPS certificate. Includes the DNS record and check commands."
---

After this guide your domain opens the app over HTTPS, with a certificate that Levelrail issues and renews.

You need a deployed app, and ports 80 and 443 on the server open to the internet.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Create a DNS record">
At your DNS provider, create an `A` record for the name, for example `shop.example.com`, that points to the server's public IP. Use `AAAA` for an IPv6-only server. A subdomain can use a `CNAME` to the server's hostname instead.
</Step>
<Step title="Add the domain to the app">
Open the app, go to **Domains**, choose **Add domain**, type the name and choose **Save domains**.
</Step>
<Step title="Enable HTTPS and check the state">
Open **Domains** in the sidebar. If HTTPS is not enabled yet, choose **Enable HTTPS** (needed once per server). The list shows the DNS and certificate state of each domain.

<Frame>
  <img src="/assets/screenshots/domains-list-light.png" alt="Levelrail Domains page listing each domain with its app, DNS and certificate state" className="block dark:hidden" />
  <img src="/assets/screenshots/domains-list.png" alt="Levelrail Domains page listing each domain with its app, DNS and certificate state" className="hidden dark:block" />
</Frame>
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
dig +short shop.example.com
levelrail-cli apps domains add web shop.example.com
levelrail-cli domains check web shop.example.com
levelrail-cli domains cert shop.example.com --wait
levelrail-cli domains diagnose shop.example.com
```

`domains cert` turns on public certificates for the whole server and asks for one. DNS changes can take minutes to hours, depending on the record's TTL.
</Tab>
</Tabs>

## Frequently asked questions

### How long does the certificate take?

Usually under a minute once DNS points at the server. Enabling HTTPS is capped at five attempts per hour, so check DNS first.

### Can I rehearse without using up attempts?

Yes. Add `--staging` to `levelrail-cli domains cert shop.example.com` to use the test CA. Browsers do not trust staging certificates.

### My domain is behind Cloudflare. What now?

Follow [Behind Cloudflare](/behind-cloudflare) for the proxy and TLS settings that work with Levelrail.

## Related

- [Domains and ingress](/domains-and-ingress) covers routing, redirects and a walkthrough for your first domain.
- [Domain certificates](/domain-certificates) explains issuance and renewal.
