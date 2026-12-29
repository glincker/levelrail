---
title: "Handy commands"
description: "Short commands for everyday jobs: wait for approvals, follow logs across apps, restart one instance, check a published site, rebuild affected apps and more."
"og:url": "https://docs.levelrail.com/handy-commands"
---

Each block is one job. Add `-h` to any command for its flags.

## Follow logs from several apps

```bash
levelrail-cli logs follow web worker
levelrail-cli logs follow --project shop
```

## Wait for a deploy approval in CI

```bash
levelrail-cli deploy-approvals wait <id> --timeout 30m
```

The exit code tells a script whether it was approved, rejected or expired, or still pending.

## Restart one instance

```bash
levelrail-cli apps containers web
levelrail-cli apps instances restart web <id>
```

The other instances keep running.

## Set a deploy time budget

```bash
levelrail-cli apps deploys budget set web 5m
levelrail-cli apps deploys budget get web
```

The deploy duration alert names apps that go over it.

## Leave a note on a deploy

```bash
levelrail-cli apps deploys note web <deploy-id> "hotfix for checkout"
```

## Check a published static site

```bash
levelrail-cli pages checks my-site --fail-on fail
```

It scores broken links, large files and missing tags.

## Rebuild apps affected by an advisory

```bash
levelrail-cli supply-chain search <advisory-id> --rebuild        # list what can be rebuilt
levelrail-cli supply-chain search <advisory-id> --rebuild --yes  # queue the rebuilds
```

## Export scan exceptions as OpenVEX

```bash
levelrail-cli apps scan exceptions export web > web.vex.json
```

## Copy between storage buckets

```bash
levelrail-cli storage buckets copy --from <id> --to <id>
```

## Review what an agent changed

```bash
levelrail-cli agents session <agent-id>
```

Changes are grouped into sittings, each with what reversing it would take. Nothing is changed.

## See what your token can see

```bash
levelrail-cli system context
```

## Accept a server's configuration baseline

```bash
levelrail-cli nodes baseline <node>
levelrail-cli nodes baseline accept <node> --revision <revision>
```

Needs a root token and covers the control plane's own server.
