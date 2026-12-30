---
title: "How to restore a database in Levelrail"
sidebarTitle: "Restore a database"
description: "Restore a database from a backup as a new database, which leaves live data alone, or in place, which overwrites it."
---

After this guide you have a database restored from a backup. Prefer restoring as a new database: it creates a fresh copy and never touches live data. Restoring in place overwrites the live database, so use it only when that is what you want.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the backups">
Open the database and go to **Backups**. Each row shows the status, time and backup target.
</Step>
<Step title="Choose the restore">
Choose **Restore as new** to create a new database from the backup. Choose a restore in place only when you accept that live data is replaced.
</Step>
<Step title="Check the result">
Open the new database, or the restored one, and confirm the data is what you expected.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli backups list main
levelrail-cli backups restore-as-new main --backup ID --new-name main-restored
levelrail-cli backups restore main --backup ID --confirm main
```

`restore-as-new` needs the backup id and a name for the new database. `restore` overwrites `main` and needs `--confirm` with the database name. Use `--latest` instead of `--backup ID` to take the newest backup.
</Tab>
</Tabs>

## Before you restore in place

Restoring in place replaces what is in the live database. Take a fresh backup first with `levelrail-cli backups trigger main --target TARGET_ID`, and stop the apps that write to the database.

## Frequently asked questions

### Can I restore one table only?

Yes. `levelrail-cli backups restore-table` restores a single table from a backup. Check its help output for the exact arguments.

### Can I restore only the app that uses the database?

Yes. `levelrail-cli backups restore-app` restores an app from a backup. Check its help output first.

### How do I know the backup is good?

Run `levelrail-cli backups verify` on it, or check `backups verifications` for past results.

## Related

- [Back up and restore databases](/database-backup-and-restore)
- [Back up a database](/back-up-a-database)
- [Roll back a deploy](/roll-back-a-deploy)
