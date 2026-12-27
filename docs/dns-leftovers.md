# Leftover DNS records

Apps and servers come and go, their DNS records often stay. A record that points at an address you no longer hold lets whoever gets that address answer for your name. This check lists the records of a zone that point here (or at nothing) and that Levelrail does not serve.

## What is checked

Only `A`, `AAAA` and `CNAME` records below the zone apex. A record is offered for deletion only when it points to this server's public address (detected, or saved under the server address setting) and nothing here uses the name.

In use: app, environment, static site, redirect, parked, standalone, preview and mail domains, domains held by an unfinished app import, the dashboard, registry, status page, agent, mail relay, vault, sign-in and backup storage hosts, the automatic record CNAME target, and host names found in any text setting. Every name under an automatic host name base (apps base domain, preview domain, local domain, DNS base domain) counts as in use, whether or not an app holds it today. When a base is the zone itself, every name is in use and the panel and CLI say so.

Agent addresses that were replaced are remembered and count as in use. Addresses replaced before this version are unknown until you add them by hand.

A `CNAME` to a name that is missing from the zone is shown but never deleted: providers serve some names, such as load balancers, outside their record list.

Never offered: the apex, `NS` records, alias and routing record sets, tunnel targets, names starting with `_`, and any name that an `MX`, `SRV`, `NS`, `CNAME`, `ALIAS`, `ANAME`, `HTTPS`, `SVCB`, `DNAME` or alias record in one of your zones points to. Records that point elsewhere are counted only.

"Levelrail does not serve this name" does not mean unused. Another program on the server (a mail server, a game server, SSH) may rely on it, so nothing is ticked for you.

If no public address is known (for example behind NAT with only a private address), no record is reported as pointing here. If any domain list, zone or Cloudflare account cannot be read, the check stops with an error. When not every connected Cloudflare account can be read (the login may not, or a token is expired, invalid or has no DNS access), the result says "not checked" and nothing is offered.

Records that point to a server you deleted are listed too, because whoever gets that address next can serve the name. A provider may already have given the address to another machine of yours that is not registered here, so check before removing.

After you destroy or retire a server, a notice links to the DNS page. There, **Check all zones for destroyed servers** lists, across zones, the records that still point at destroyed servers, so you can pick which to delete.

## Use it

On the zone page under **DNS**, open the records tab and choose **Find leftover records**. Or:

```sh
levelrail-cli dns leftovers                      # every zone
levelrail-cli dns leftovers example.com
levelrail-cli dns leftovers delete example.com --name old --dry-run
levelrail-cli dns leftovers delete example.com --name old --yes
```

Before deleting, the CLI and the dashboard save a JSON export of the zone, and stop if that fails. Import it to put records back, see [DNS](./dns.md).

## Safety

Reading needs the `read` ability. Deleting needs `root` and is refused for agent tokens. Before every single record the delete reads the zone and then every domain list again, and skips a record whose values changed or that is in use now. It stops at the first provider error. Each delete is audited as `dns_record.delete`.

## Settings

- `dns.leftovers_max_zones` (default 100): with more zones than this the check refuses to answer.
- `dns.leftovers_delete_max` (default 20, at most 20): records one delete request may remove.
- `dns.leftovers_cache_seconds` (default 60): how long the check reuses what it read from other zones. A delete never uses it.
