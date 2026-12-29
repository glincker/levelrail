---
title: "Control plane recovery"
description: What happens when the single control plane machine is lost, what survives, and how to recover onto a new host.
"og:url": "https://docs.levelrail.com/control-plane-recovery"
---

## One control plane, no HA

A Levelrail install has one control plane machine. There is no high availability today. [ADR 037](https://github.com/glincker/levelrail/blob/main/adr/037-control-plane-ha-replication.md) (accepted as a spike, opt-in) and [ADR 047](https://github.com/glincker/levelrail/blob/main/adr/047-warm-standby-control-plane-promote-drill.md) (proposed) describe replication and a warm standby. The roadmap lists high availability as "design and drill, not a release goal yet" ([Roadmap](/roadmap)).

## Warm standby status

Proposed only. The ADR describes a second machine and a manual `levelrail standby promote`. No `standby` command exists in `cmd/` in this release, so do not plan around it.

## What is lost if it dies

Running workloads keep running. The route table keeps answering from the last sealed snapshot, and agents keep their containers up ([Resilience](/resilience)).

Stopped until recovery:

- Deploys, rollbacks, scaling and builds.
- The dashboard, API and CLI.
- Ingress changes, certificate issuance and renewal.
- Alerts and notifications, and scheduled backups.
- Wake of sleeping apps and the maintenance responses held by the control plane.

New containers get restart policy `unless-stopped` (setting `containers.restart_policy`), so apps return after a host reboot during an outage. Containers created earlier keep `no` until redeployed ([Feature status](/feature-status)).

## A restart during a deploy

On start the control plane settles every deploy that was running when it stopped. Nothing is left showing as running.

| Where the deploy was | What happens | What you see |
| --- | --- | --- |
| It had already cut over to the new image | The rollout is resumed and finishes on its own | The deploy page says it was resumed. Nothing to do |
| It had not cut over, or that cannot be told because it rebuilt the image already live | The deploy is marked failed and is not resumed. Some changes may already be applied, for example some services of a compose app | The deploy page says so and offers Retry, which builds the same commit again |
| It was a held deploy being released | It goes back to held and is released again | A held deploy |
| It was still queued | It stays queued and runs | A queued deploy |

`levelrail-cli apps deploys show <app>` prints the same line, with the command that retries it. Both of the first two cases also record a `resume` step on the deploy and an event on the app.

## What a backup holds

The encrypted off-box backup holds `levelrail.db` and `alerting.db` (alert rules and channels). It also holds the ingress certificate store and the ACME account key, so a rebuilt server serves HTTPS right away instead of re-issuing and hitting CA rate limits. Turn that off with `levelrail-cli control-plane-backups schedule set --exclude-certs` (on again with `--include-certs`); it applies to the next backup and never touches the running server. `schedule show` sizes the store, `restore` lists what it puts back, and the restore preflight shows per backup whether it holds them. It does not hold volume data or the age identity. Details are in [Control plane backup](/control-plane-backup). The master key and agent CA come from the escrow bundle ([Disaster recovery](/disaster-recovery)).

## Recover onto a new host

1. Provision a new machine and install the same or a newer release.
2. Recover the master key from the escrow bundle or `APP_MASTER_KEY`.
3. Run a restore dry run, then the real restore from the newest off-box backup. Both are offline commands.
4. Check Alerts: rules and channels come back with the restore.
5. Start the control plane, update DNS to the new address and let agents reconnect.

Step by step with commands: [the runbook](/disaster-recovery#runbook-the-control-plane-machine-is-gone). Restoring on a new machine: [Control plane backup](/control-plane-backup#restoring-on-a-new-machine).

## RPO and RTO

No numbers are promised. The documents say:

- **RPO** is the interval between off-box backups. A restore loses changes since the newest backup.
- **RTO** is however long a person takes to provision, restore and repoint DNS. ADR 047 states this directly.
- The runbook was run end to end on one machine against a local S3 server. It was not timed and not run across real regions ([Disaster recovery](/disaster-recovery)).

To get a real RPO, set the backup schedule and retention yourself and run the drill regularly. Measure your own RTO. Set `cp_dr.drill_target_minutes` to make the doctor warn when a drill takes longer than the time you can accept (0 turns it off).
