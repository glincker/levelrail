---
title: "Levelrail DG1 Domains"
sidebarTitle: "DG1 Domains"
description: "Levelrail DG1 Domains is the domain gateway: domains, DNS, certificates and ingress. Every domain arrives with HTTPS on board."
"og:url": "https://docs.levelrail.com/products/dg1"
product: dg1
code: DG1
slug: dg1
motto: "Every domain arrives with HTTPS on board."
---

Levelrail DG1 Domains is the domain gateway: domains, DNS, certificates and ingress. Use it to point a name at an app and get a working certificate.

**Why DG1:** D for Domain, G for Gateway, and no letter repeats, so the code ends in 1.

## What it does

- Add domains to apps and check that DNS points at your server.
- Certificates issued for you, including wildcards with a supported DNS provider.
- DNS zones and records at Cloudflare, Route 53 or Google Cloud.
- CDN and caching, per domain edge controls and dynamic DNS.
- Move a domain with no downtime.

## Try it

```bash
levelrail-cli domains check <app> your-domain.example.com
levelrail-cli dns zones list
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail PT1 Tunnels](/products/pt1): private tunnels that publish apps without opening a port
- [Levelrail LB1 Balancer](/products/lb1): the HTTP load balancer (experimental)

## Guides

- [Domains and ingress](/domains-and-ingress)
- [Domain setup stepper](/domains)
- [Zero to HTTPS](/zero-to-https)
- [DNS zones and records](/dns)
- [DNS zones and nameserver delegation](/dns-zones)
- [TLS certificates and wildcard domains](/domain-certificates)
- [CDN and caching](/cdn-and-caching)
- [Domain controls: WAF, redirects and auth](/domain-edge-controls)
- [Dynamic DNS](/dynamic-dns)
- [Move a domain with no downtime](/move-a-domain-with-no-downtime)
