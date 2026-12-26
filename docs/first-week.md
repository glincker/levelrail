---
title: "First week checklist"
description: "Seven things to set up in your first week with Levelrail before you rely on it: master key backup, HTTPS, a domain, secrets, a database with backups, an alert and a control plane backup."
"og:url": "https://docs.levelrail.com/first-week"
---

Once your first app runs, do these seven things in this order. Each is one step with a link to the full page.

1. **Back up `master.key`.** Every stored secret is encrypted with `/var/lib/levelrail-data/master.key`, and nothing can recover it if it is lost. Copy it somewhere off the server. See [Getting started](/getting-started#1-install).
2. **Turn on HTTPS.** Point an `A` record at the server and attach the domain. Keep an SSH tunnel to port 8080 as a second way in before you close it. See [Go live](/go-live).
3. **Add a domain to your app.** Add it on the app's page in the dashboard, or check that it reaches the control plane with `levelrail-cli domains check <app> <domain>`. See [Domains and ingress](/domains-and-ingress).
4. **Set environment variables and secrets.** Set them on the app's page in the dashboard, or use `levelrail-cli env set <app> KEY=VALUE --apply`. See [Environment and secrets](/environment-and-secrets).
5. **Add a database and back it up.** Create it under **Databases**, then open **Backups** and use **Protect everything** to schedule a backup for every resource that has none. Nothing changes until you apply. Prove a restore with `levelrail-cli backups readiness`. See [Managed databases](/managed-databases) and [Prove your backups work](/prove-your-backups-work).
6. **Get told when something breaks.** Add a channel under **Settings**, **Notification channels**. In the setup guide, **Send all other alerts to** your channel (beta) makes it the default for alerts with no other route. From a terminal, read the inbox with `levelrail-cli alerts inbox list`. See [Alert inbox](/alert-inbox).
7. **Back up the control plane.** Open **Settings**, then the control plane backup page, and take a snapshot. From a terminal, use `levelrail-cli control-plane-backups create`, then `levelrail-cli control-plane-backups verify <name>`. Snapshots never hold the master key, so item 1 still matters. See [Backups and storage](/backups-and-storage).

If **Settings**, **Doctor** reports that the server has no swap, its fix (beta) can add a swap file after showing you the changes. From a terminal, run `levelrail-cli fixes preview host.swap.create`. See [Fix-it engine](/fix-it).

## What next

- [Upgrade safely](/upgrade-safely): plan, back up, upgrade, roll back.
- [Troubleshooting](/troubleshooting): find a fix by what you see.
- [Concepts](/concepts): the vocabulary in one page.
