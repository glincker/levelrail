---
title: "Levelrail SA1 Stacks"
sidebarTitle: "SA1 Stacks"
description: "Levelrail SA1 Stacks is spec and apply: your setup as code. Your whole setup in one file."
"og:url": "https://docs.levelrail.com/products/sa1"
product: sa1
code: SA1
slug: sa1
motto: "Your whole setup in one file."
---

Levelrail SA1 Stacks is spec and apply: your setup as code. Use it to keep your setup in git and apply it the same way every time. Parts of platform as code are behind the `iac` flag, as listed in [Feature status](/feature-status).

**Why SA1:** S for Spec, A for Apply, and no letter repeats, so the code ends in 1: write the spec, then apply it.

## What it does

- Describe apps and resources in files and preview the plan.
- Apply a file, a folder or stdin.
- Server side apply.
- A Terraform provider.

## Try it

```bash
levelrail-cli apply -f infra/ --dry-run --exit-code
levelrail-cli apply -f infra/ --yes
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail AC1 Catalog](/products/ac1): the one-click app catalog and templates
- [Levelrail IA2 Approvals](/products/ia2): identity, access and approvals

## Guides

- [Platform as code](/platform-as-code)
- [app.yaml reference](/app-spec-reference)
- [Stacks and GitOps](/stacks)
- [Server-side apply](/server-side-apply)
- [Terraform and OpenTofu provider](/terraform-provider)
