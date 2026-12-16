---
title: "Export and import DNS records with the Cloudflare hub"
sidebarTitle: "Cloudflare DNS import"
description: Read a Cloudflare zone from Levelrail, export it as a zone file, preview an import with a dry run, and change records safely.
"og:url": "https://docs.levelrail.com/tutorials/import-dns-records-from-cloudflare"
---

In this tutorial you connect Cloudflare to Levelrail, list the records of a zone, export them to a BIND zone file as a backup, and import a file back with a preview first. Records are shown with their owner, so you can tell what Levelrail created and what you made by hand.

## Before you start

- A running Levelrail instance and the CLI logged in to it.
- A scoped Cloudflare API token (not a Global API Key) with these permission groups:
  - Zone: Zone: Read
  - Zone: DNS: Edit
- The token saved to a file such as `./cf-token`.

<Steps>
<Step title="Connect the token">

```bash
levelrail-cli cloudflare connect --token-file ./cf-token
levelrail-cli cloudflare status
```

The `dns` feature should read enabled. If not, `levelrail-cli cloudflare scopes` names the missing permission. In the dashboard this is under Hubs, then Cloudflare.

</Step>
<Step title="List the records">

```bash
levelrail-cli cloudflare dns list --zone example.com
```

`--zone` takes the zone name or id.

</Step>
<Step title="Export the zone as a backup">

```bash
levelrail-cli cloudflare dns export --zone example.com > example.com.zone
levelrail-cli cloudflare dns export --zone example.com --format json > example.com.json
```

`bind` is the default format. Keep the file somewhere outside the server.

</Step>
<Step title="Preview an import">

```bash
levelrail-cli cloudflare dns import --zone example.com --file ./example.com.zone --dry-run
```

The plan lists what would be added, updated or deleted. A dry run changes nothing and needs no authenticator code. `--file -` reads from stdin, and a `.json` file is read as JSON unless you pass `--format`.

</Step>
<Step title="Apply the import">

```bash
levelrail-cli cloudflare dns import --zone example.com --file ./example.com.zone
```

The default mode is `merge`: it adds and updates records and deletes nothing. `--mode replace` also deletes records that are missing from the file. Replace, and any import that changes many records, needs `--otp <AUTHENTICATOR_CODE>`.

</Step>
<Step title="Change a single record">

```bash
levelrail-cli cloudflare dns add --zone example.com --type A --name app --content 203.0.113.10 --comment "app server"
levelrail-cli cloudflare dns set <RECORD_ID> --zone example.com --content 203.0.113.11
levelrail-cli cloudflare dns rm <RECORD_ID> --zone example.com
```

`set` sends only the flags you name. Records Levelrail did not create answer 409 on `set` and `rm`. `--force` edits them anyway and needs `--otp`.

</Step>
</Steps>

## Verify

Run `levelrail-cli cloudflare dns list --zone example.com` again and compare it with the plan. Check the change from outside with `dig app.example.com`.

## Undo

Import the export you took in step 3 with `--mode replace --otp <AUTHENTICATOR_CODE>`, after a dry run. To remove one record, use `dns rm`. To stop Levelrail touching the zone, run `levelrail-cli cloudflare disconnect`, which deletes the stored token.

## Where to go next

- [DNS](/dns): how Levelrail manages records for apps.
- [Put an app behind Cloudflare Tunnel and Access](/tutorials/cloudflare-protect-an-app).
