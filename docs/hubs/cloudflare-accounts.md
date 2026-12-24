---
title: "Several Cloudflare accounts"
description: "Connect more than one Cloudflare account. DNS records, tunnels and certificates use the account that holds the domain's zone."
---

Connect more than one Cloudflare account to the same server. For each domain, DNS records, tunnels and certificates use the account that holds its zone, so there is no default account to choose.

## Add an account

Put the API token in a file, then run:

```bash
levelrail-cli cloudflare accounts add --name Agency --token-file token.txt
levelrail-cli cloudflare accounts list
levelrail-cli cloudflare accounts rename cfa_0123456789abcdef "Client work"
levelrail-cli cloudflare accounts remove cfa_0123456789abcdef
```

- Adding an account never replaces one. The first account connected is the **primary** account.
- The token is checked first, then stored encrypted. It is never returned by the API or the CLI.
- Removing an account deletes its stored token. Records and tunnels at Cloudflare stay as they are.

## How the account is chosen

- The account with the longest matching active zone wins. If `sub.example.com` is its own zone in a second account, `app.sub.example.com` uses that account.
- If no account holds the zone, the change is refused. The primary account is not used instead.
- An account that cannot be read right now keeps its last known zones. Only domains in those zones are refused, the other accounts keep working. An account whose zones were never listed stops every change until they are.
- With one account connected, nothing changes.
- A Cloudflare DNS token saved under **Domains** still comes first for DNS records and certificates.
- New zones are created in the primary account.

A tunnel only serves names from its own Cloudflare account. Publishing a domain from a second account uses a tunnel there, and this server runs one connector, so the preview asks before it switches.

## Who can use it

Managing accounts needs the root ability. Accounts other than the primary are root only: a team grant covers the primary account and never reaches one you add later.

The Cloudflare pages and the other `levelrail-cli cloudflare` commands (zones, cache, R2, Workers, Access, tokens) show the primary account.

## API

| Call | What it does |
| --- | --- |
| `GET /api/v1/cloudflare/accounts` | Lists accounts with their last check and zones |
| `POST /api/v1/cloudflare/accounts` | Adds an account: `token`, optional `name` |
| `PATCH /api/v1/cloudflare/accounts/{id}` | Renames an account: `name` |
| `DELETE /api/v1/cloudflare/accounts/{id}` | Removes an account and its token |
