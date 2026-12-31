---
title: "How to run a scheduled job in Levelrail"
sidebarTitle: "Run a scheduled job"
description: "Preview the run times of a cron schedule, create a recurring job for an app, run it once to check it, and read its history and logs with levelrail-cli."
---

After this guide an app runs a command on a cron schedule, you have checked the run times, and you have seen one run succeed.

You need a running app and [`levelrail-cli`](/install-the-cli) signed in to your server. The examples use an app named `web`.

## Check the run times first

`jobs next` prints the next run times for a cron expression without creating anything. Use it before you save a schedule so you know when the job will fire.

```bash
levelrail-cli jobs next --schedule "0 3 * * *" --timezone Europe/London --count 5
```

`--count` sets how many upcoming times to print. Pick the zone that matches the time you care about.

## Create the job

Give the job a name, the cron schedule and the command after `--`.

```bash
levelrail-cli jobs create web nightly-report --schedule "0 3 * * *" -- node scripts/report.js
levelrail-cli jobs list web
```

Write the command so that running it twice does no harm, because a failed run can be retried.

## Run it once to check

Do not wait for the first scheduled time. Run the job now and wait for the result.

```bash
levelrail-cli jobs run web nightly-report --wait
levelrail-cli jobs history web nightly-report --limit 5
levelrail-cli jobs logs web nightly-report
```

`jobs history` lists recent runs with their status. `jobs logs` prints the output of the latest run. Add `--run RUN_ID` to read an older run.

## Pause, resume or stop a run

```bash
levelrail-cli jobs pause web nightly-report
levelrail-cli jobs resume web nightly-report
levelrail-cli jobs cancel web nightly-report RUN_ID
```

`jobs pause` stops future runs and leaves the job in place. `jobs cancel` stops a run that is already going. Replace `RUN_ID` with the id that `jobs history` printed.

## Frequently asked questions

### Which cron format does it accept?

Use the standard five fields: minute, hour, day of month, month and day of week. `0 3 * * *` runs every day at 03:00 in the zone you chose.

### How do I stop a job for good?

Run `levelrail-cli jobs delete web nightly-report`. Pause it first if you only need a break.
