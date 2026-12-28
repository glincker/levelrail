---
title: "Recover a lost server"
description: Bring a new machine back to a working server, with its databases and app volumes.
"og:url": "https://docs.levelrail.com/how-to/recover-a-lost-server"
---

You need a control plane backup, its escrow bundle, and backups of your databases and volumes on storage the new machine can reach.

1. Restore the control plane on the new machine. Follow [Disaster recovery](/disaster-recovery).
2. Sign in and open Settings, Recovery report. Or run `levelrail-cli control-plane rehydrate plan`.
3. Read the plan. A row without a usable backup is blocked, so its data will not come back.
4. Untick the rows you do not want. For a volume that already holds files, tick the replace box only if the backup should win.
5. Run the recovery and confirm it is you. From the CLI: `levelrail-cli control-plane rehydrate run --yes`.
6. Retry or skip the rows that failed. Apps that wait on them stay stopped.
7. Point your DNS records at the new machine.

See [Whole-server recovery](/whole-server-recovery) for the order, safety rules and limits.
