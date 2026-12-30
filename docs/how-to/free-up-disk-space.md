---
title: "How to free up disk space in Levelrail"
sidebarTitle: "Free up disk space"
description: "See what takes the most disk, preview what a cleanup would remove, then run the cleanup for each kind of data."
---

After this guide you know what fills the disk on your Levelrail server and have removed old data safely. Cleanup only deletes data past its retention window, and a preview deletes nothing.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the cleanup center">
Go to **Settings**, then **Cleanup**. Each data type shows its retention, its mode and how much space it uses.
</Step>
<Step title="Preview before you delete">
Set the mode of a data type to **preview** if you want a scheduled dry run. A preview records how many rows it would delete and removes nothing.
</Step>
<Step title="Run the cleanup">
Start the cleanup for the data type you want to shrink, and check the run history for the result.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli system disk
levelrail-cli cleanup list
levelrail-cli cleanup preview ID --days 30
levelrail-cli cleanup run ID --days 30 --yes
```

`system disk` shows current usage and, with `history`, how fast it grows. `cleanup list` shows each target and its id. `cleanup preview` reports how many rows and bytes a run would delete. `cleanup run` deletes; without `--dry-run` it prints the preview count first and needs `--yes`.
</Tab>
</Tabs>

## Check unused Docker data

Stopped containers, unused images and build cache are managed by the automatic cleanup policy, not the cleanup center. To see what is unused, run:

```bash
levelrail-cli unused
```

## Frequently asked questions

### Does a cleanup delete a running app's data?

No. A run never deletes rows younger than its retention window, and it stops between slices if you cancel it.

### The disk is still full after a cleanup. Why?

Deleting rows does not always give space back to the disk. Reclaiming disk space is a separate action and is never run by a cleanup. If the disk is still short, check `levelrail-cli system disk` for the largest user.

### How do I keep the disk from filling again?

Lower the retention of a data type you do not need long, or set its mode to **on** so the scheduled cleanup runs. The forecast in `system disk history` shows when the disk would fill at the current rate.

## Related

- [Cleanup center](/cleanup-center)
- [Back up and restore databases](/database-backup-and-restore)
- [Let an app sleep when idle](/let-an-app-sleep-when-idle)
