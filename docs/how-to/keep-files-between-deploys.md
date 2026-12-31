---
title: "How to keep files between deploys"
sidebarTitle: "Keep files between deploys"
description: "Add a named volume to an app, redeploy it, confirm the file is still there, and back the volume up to a backup target."
---

After this guide an app keeps its uploads or data across redeploys. A file written to the volume is still there after the app is redeployed, and the volume has a backup.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Add a volume">
Open the app's storage settings and add a volume with a name and the path the app writes to, such as `/app/uploads`.
</Step>
<Step title="Redeploy">
Redeploy the app so the volume is mounted at the path. Copy any files the app needs into the volume after it is mounted.
</Step>
<Step title="Confirm the file is still there">
Write a test file from the app, redeploy again, and check that the file is still there.
</Step>
<Step title="Back it up">
Pick a backup target under **Backup targets**, then run a backup of the volume and confirm it finished.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli backup-targets list
levelrail-cli apps volumes attach web --name uploads --path /app/uploads
levelrail-cli apps restart web
levelrail-cli app-volume-backups trigger web uploads --target <target id>
levelrail-cli app-volume-backups list web uploads
```

`apps volumes attach` adds a new named volume at the path. `apps restart` remounts it. `app-volume-backups trigger` takes a manual backup to the target you name, and `app-volume-backups list` shows the backup history so you can confirm it succeeded.
</Tab>
</Tabs>

## Check it worked

Run `levelrail-cli app-volume-backups list web uploads` and look for a succeeded backup. Then restart the app and check the test file is still there.

## Frequently asked questions

### Does a redeploy delete the volume?

No. A redeploy keeps named volumes. Data is removed only when you delete the app with its data (`apps delete --delete-data --confirm NAME`) or wipe the volume on purpose.

### How often should volumes be backed up?

Set a schedule with `app-volume-backups schedule set web uploads --target <target id> --cron EXPR`, and remove it with `schedule clear`.

### Can I restore a backup to a new volume without touching the live one?

Yes. Use `app-volume-backups restore-as-new` with the backup id. It creates a separate volume and leaves the live one alone.

## Related

- [Back up a database](/how-to/back-up-a-database)
- [Roll back a deploy](/how-to/roll-back-a-deploy)
- [Storage and volumes](/storage-and-volumes)
