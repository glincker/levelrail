---
title: "How to back up a database in Levelrail"
sidebarTitle: "Back up a database"
description: "Take a backup of a Levelrail database to your S3-compatible backup target, verify it, and check the history. Dashboard and CLI steps."
---

After this guide a database has a fresh backup in your backup target, and you have checked that the backup is usable.

You need a running database and a backup target. Add a target under **Settings, Backup targets** first.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the database">
Open **Databases** and pick the database. The list shows each engine, version and health.

<Frame>
  <img src="/assets/screenshots/databases-list-light.png" alt="Levelrail databases list showing name, health, engine and version" className="block dark:hidden" />
  <img src="/assets/screenshots/databases-list.png" alt="Levelrail databases list showing name, health, engine and version" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Find the Backups card">
On the **Overview** tab, scroll to the **Backups** card.
</Step>
<Step title="Pick the target and press Back up now">
Choose the backup target in the target picker, then press **Back up now**. The new row appears in the history with its status.
</Step>
<Step title="Verify the backup">
When the row succeeds, use **Verify** in the Verification column. It downloads the backup again and checks it. To prove a restore, use **Test restore**.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli backup-targets list
levelrail-cli backups trigger main --target TARGET_ID
levelrail-cli backups list main
levelrail-cli backups verify main --backup BACKUP_ID
levelrail-cli backups verifications main --backup BACKUP_ID
```

`main` is the database name. Replace `TARGET_ID` with an id from the first command and `BACKUP_ID` with one from `backups list`. Wait for the backup to succeed before you verify. Create a target with `levelrail-cli backup-targets create` if the list is empty.
</Tab>
</Tabs>

## Frequently asked questions

### Why does Back up now fail with 501?

The control plane has no master key configured, so it cannot encrypt backup credentials. The install script creates one. On a custom setup, configure it, then retry.

### Is a finished backup the same as a working one?

Not necessarily. Verify it and run a test restore. A copy on the same server is also lost if the server is lost.

### How do I schedule backups?

Run `levelrail-cli backups schedule set main --target TARGET_ID --cron "0 3 * * *"`. See [Database backup and restore](/database-backup-and-restore) for the options.

## Related

- [Database backup and restore](/database-backup-and-restore) covers restore, restore as new and point-in-time recovery.
- [Backups and storage](/backups-and-storage) explains backup targets.
