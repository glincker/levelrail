---
title: "How to fix a certificate that never arrives in Levelrail"
sidebarTitle: "Fix a certificate"
description: "Work through DNS, open ports, a proxy in front of the server and the certificate authority's rate limit, then retry the request once the cause is gone."
---

After this guide you know why an HTTPS certificate for your domain has not been issued, which check is failing, and when a retry will work. Levelrail asks a public certificate authority, Let's Encrypt, for a certificate after the domain points at your server. Most stuck certificates come from one of four causes below.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the domain">
Open the app, go to **Domains** and select the domain. The certificate panel shows its state and the last error from the certificate authority.
</Step>
<Step title="Read the error and the next step">
The panel names the failing check. If it says the authority is rate limiting the hostname, it shows a next safe time. Do not retry before that time.
</Step>
<Step title="Fix the cause">
Correct the DNS record, open the port, or remove the proxy in front of the server, as described below.
</Step>
<Step title="Retry the certificate request">
Use the retry action in the same panel once the cause is fixed. A certificate that was already issued renews on its own.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli domains tls-cert get web example.com
levelrail-cli domains tls-cert renew web example.com --wait --reason "DNS fixed"
```

`domains tls-cert get web example.com` shows the certificate state for that domain. `domains tls-cert renew` forces a new request. Add `--wait` to see the authority's error if the new attempt fails. Give a `--reason` so the request is logged with why you forced it.
</Tab>
</Tabs>

## Check DNS

The domain's A record (or AAAA record for IPv6) must point at this server's public address. Check it from outside your network. A record that still points at an old server, a typo, or a CNAME to a host that does not resolve blocks the request.

A CAA record that names another certificate authority also blocks Let's Encrypt. Remove it or add Let's Encrypt to it.

After you change DNS, wait for it to spread before you retry. Retrying too early uses up one of your failed attempts.

## Check the ports

Let's Encrypt checks the domain over port 80 with the HTTP challenge, so port 80 must answer on this server's address. Open it in your server firewall and in any cloud firewall in front of the server. See [cloud firewall rules](/cloud-firewall-rules) for the usual provider settings.

## Check for a proxy in front

If a proxy or CDN terminates TLS before the request reaches Levelrail, the authority sees the proxy's certificate, not yours, and the request does not finish. Either turn off TLS in the proxy and let Levelrail issue the certificate, or keep the proxy and do not ask Levelrail for one. A Cloudflare tunnel is a different path; see [Cloudflare tunnel](/cloudflare-tunnel).

## Respect the rate limit

Let's Encrypt limits failed validations per hour and duplicate certificates per week. Each failed attempt counts, so a retry loop makes the limit last longer. When the panel shows a next safe time, wait until it passes. To test without the limit, turn on the staging option in the Domains settings first; staging certificates are not trusted by browsers.

## Retry when the cause is gone

Use the retry action in the panel or `domains tls-cert renew` once DNS, the ports and the proxy are right. If the request still fails, read the authority's error with `--wait`. It names the check that failed.

If you already have a certificate from another authority, upload it with `domains tls-cert set` instead of waiting for automatic issuance.

## Frequently asked questions

### The certificate shows as self-signed. Is that a failure?

Not always. Until a public certificate is issued, Levelrail serves a certificate from its internal issuer, so the site loads with a browser warning. That is expected for a new domain. It stays until the public request succeeds.

### I changed DNS an hour ago and the request still fails. Why?

Check the record from outside your network with a DNS lookup tool. Your local resolver may still hold the old answer. Once the public answer is correct, retry.
