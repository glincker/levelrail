---
title: "Levelrail AP1 Apps"
sidebarTitle: "AP1 Apps"
description: "Levelrail AP1 Apps is the app platform: git push deploys, previews, pipelines and rollback. Push code. The app is live."
"og:url": "https://docs.levelrail.com/products/ap1"
product: ap1
code: AP1
slug: ap1
motto: "Push code. The app is live."
---

Levelrail AP1 Apps is the app platform: git push deploys, previews, pipelines and rollback. Use it when you want code on a server without writing deploy scripts by hand.

**Why AP1:** A for App, P for Platform, and no letter repeats, so the code ends in 1.

## What it does

- Deploy from GitHub, GitLab, Bitbucket or Gitea, from a Dockerfile, an image or a folder.
- Preview environments for pull requests.
- Pipelines, canary deploys and zero downtime deploys.
- One step rollback to an earlier release.
- Sleep when idle, functions and static pages.

## Try it

```bash
levelrail-cli deploy <name> --image IMAGE
levelrail-cli apps canary start web --image myorg/web:next --weight 10
levelrail-cli apps sleep enable web --after 30m
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail DG1 Domains](/products/dg1): the domain gateway: domains, DNS, certificates and ingress
- [Levelrail DB1 Databases](/products/db1): the managed database service
- [Levelrail BR2 Backups](/products/br2): backup, restore and restore drills for apps, volumes and databases

## Guides

- [Deploying and managing apps](/deploying-apps)
- [Deploy with git push](/git-push-deploy)
- [Connect a Git source to an existing app](/connect-git-source)
- [Deploy from your computer](/deploy-from-cli)
- [Preview environments per pull request](/previews)
- [Pipelines](/pipelines)
- [Canary deploys](/canary-deploys)
- [Zero-downtime deploys with Docker: readiness-gated cutover and rollback](/zero-downtime-deploys)
- [Rolling back the control plane](/rollback)
- [Sleep when idle](/sleep-when-idle)
- [Functions](/functions)
- [Static pages](/pages)
