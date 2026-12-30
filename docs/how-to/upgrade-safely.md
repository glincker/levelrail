---
title: "How to upgrade Levelrail safely"
sidebarTitle: "Upgrade safely"
description: "Preview an upgrade, take a backup, apply it and check the result. The upgrade rolls back by itself if the new release is not healthy."
---

After this guide your Levelrail server runs a newer release, with a backup taken first and a known way back. The upgrade checks the release, snapshots your data, tries the migrations on a copy and restores the old version if the new one is not healthy.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Read the update plan">
Open **Settings**, then **Updates**. Read the breaking changes between your version and the target. A change that needs acknowledgement blocks the upgrade until you tick it.
</Step>
<Step title="Check the preflight">
The preflight card shows the release signature, Docker Engine status, free disk and whether a recent control plane backup exists. Fix any item that is not green.
</Step>
<Step title="Upgrade now">
Choose **Upgrade now**. When it finishes, open the dashboard and confirm it loads and your apps are healthy.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli upgrade
levelrail-cli upgrade --plan
levelrail-cli upgrade --apply
levelrail-cli doctor
```

`upgrade` checks the running version against the latest release and takes a backup, but never upgrades by itself. `upgrade --plan` shows what an upgrade would change and changes nothing. `upgrade --apply` upgrades with automatic rollback. Run `doctor` afterwards to confirm the server is healthy.
</Tab>
</Tabs>

## Before you start

1. Make sure the master key is backed up somewhere safe. A backup never contains it.
2. Keep a recent [control plane backup](/control-plane-backup). `upgrade` takes one, but a copy you already hold is a second safety net.
3. Pick a quiet time. To wait for running work to finish, use `upgrade --apply --when-idle`.

## If the upgrade fails

The upgrade returns the server to the old release by itself when the new one is not healthy. To see past upgrades, run `levelrail-cli upgrade --history`. To return to a retained release by hand, run `levelrail-cli upgrade --list` to see the releases you can go back to, then `levelrail-cli upgrade --rollback-plan VERSION` to preview the step. For the full procedure see [Rolling back the control plane](/rollback#which-rollback-command-do-i-use).

## Frequently asked questions

### Do I need to stop my apps first?

No. Apps keep running during a normal upgrade. Use `--when-idle` if you want the upgrade to wait until running work is done.

### What if the disk is short?

The preflight tells you how much space it needs. `upgrade --apply --free-space` removes unused images and build cache first.

### Can I skip the backup?

Only with `--skip-backup`, which the upgrade refuses by default when the backup fails. Avoid it unless you have a backup you trust.

## Related

- [Control plane backup](/control-plane-backup)
- [Rolling back the control plane](/rollback)
- [Recover a lost server](/recover-a-lost-server)
