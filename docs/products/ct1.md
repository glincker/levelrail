---
title: "Levelrail CT1 Costs"
sidebarTitle: "CT1 Costs"
description: "Levelrail CT1 Costs is the cost tracker for usage, spend caps and budgets. Know what every app costs to run."
"og:url": "https://docs.levelrail.com/products/ct1"
product: ct1
code: CT1
slug: ct1
motto: "Know what every app costs to run."
---

Levelrail CT1 Costs is the cost tracker for usage, spend caps and budgets. Use it to see what each app uses and to stop a runaway bill.

**Why CT1:** C for Cost, T for Tracker, and no letter repeats, so the code ends in 1.

## What it does

- Usage and cost per app, tag or project.
- A cost explorer and cost estimates.
- Spend caps (beta) and budgets with an action when a limit is hit.
- Tips for lowering infrastructure cost.

## Try it

```bash
levelrail-cli costs explore --by tag --period 30d
levelrail-cli usage report --by tag
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail P2 Placement](/products/p2): the placement planner that decides which node runs each app
- [Levelrail I2 Incidents](/products/i2): alerts, monitors, logs, metrics and incidents in one place
- [Levelrail NC2 Nodes](/products/nc2): the node control center for every server in your fleet

## Guides

- [Usage and cost](/usage-and-cost)
- [Cost explorer and budgets](/cost-explorer)
- [Cost estimate](/cost-estimate)
- [Spend caps](/spend-caps)
- [Lower infrastructure cost](/lower-infrastructure-cost)
