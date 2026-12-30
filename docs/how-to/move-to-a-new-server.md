---
title: "How to move Levelrail apps and data to a bigger server"
sidebarTitle: "Move to a new server"
description: "Enroll the bigger server, copy databases and volumes, check the copy matches the old server, then switch the domain over with a rollback path."
---

After this guide your apps and their data run on a bigger server, the old server is no longer serving traffic, and you know how to return if something is wrong. The move has four parts: add the new server, copy the data, check it matches, then cut over. The full reference is in the [migration reference](/migration-reference).

Do the steps in order. Nothing on the old server is changed by the read-only steps.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Add the new server">
Enroll the bigger server first, as in [add another server](/how-to/add-another-server). Check it shows as online before you move anything.
</Step>
<Step title="Inventory the old database server">
Open the migration wizard and start a session for the old server. It lists each database and what it needs. Nothing is created yet.
</Step>
<Step title="Copy the selected databases">
Choose the databases to copy and start the copy. Wait until each one reports finished.
</Step>
<Step title="Check the copy matches">
Run the parity check. Every database and volume must match the old server before you switch.
</Step>
<Step title="Cut over">
Switch the domains to the new server and check the app answers. Keep the old server running until the check passes.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli migrate server --engine postgres --host db.old.example.com --user admin --password-stdin --list
levelrail-cli migrate server --engine postgres --host db.old.example.com --user admin --password-stdin --plan
levelrail-cli migrate server --engine postgres --host db.old.example.com --user admin --password-stdin --apply
levelrail-cli migrate volumes --source root@old-server.example.com
levelrail-cli migrate verify
levelrail-cli migrate cutover --verify
```

Run `--list` first. It reads the old server and prints its databases. `--plan` adds the preflight plan and still creates nothing. `--apply` creates the managed databases and copies them; add `--only` with a comma separated list to copy some databases. Use `--password-stdin` so the password is not in your shell history. `--node` picks the new server that hosts the databases.
</Tab>
</Tabs>

## Step 1: check the new server

Confirm the new server has enough disk and memory for the copied data plus the apps. Use [free up disk space](/how-to/free-up-disk-space) on the old server if the copy would not fit on the new one.

## Step 2: copy the databases

Run `--list` and `--plan` before `--apply`. The plan shows what would be created. When it is right, run `--apply`. The source is only read. Do not stop the old database until the copy is verified.

## Step 3: copy the volumes

Copy app files stored in volumes with `migrate volumes --source root@old-server.example.com`. Stop writes to an app before its final copy, or the newest files may be missed.

## Step 4: check the copy

Run `migrate verify` to compare the new server with the old one. Run it again with `--recheck` after any change. Do not cut over while it reports a difference.

## Step 5: cut over

Lower the DNS TTL for the domain a few hours before the move, so the switch takes effect quickly. Then run `migrate cutover --verify`. It checks that a trusted certificate is served and that the app's health path answers.

If it fails, point DNS back at the old server. Keep the old server running until the new one has passed the check and you are sure. Only then retire it.

## Frequently asked questions

### Does the move stop my apps?

Writes stop while the final copy runs. Plan the cutover for a quiet time. The old server keeps serving until you change DNS.

### Can I move back?

Yes, while the old server is still running. Point the domain back at it and check the apps answer.
