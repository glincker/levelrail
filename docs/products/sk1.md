---
title: "Levelrail SK1 Secrets"
sidebarTitle: "SK1 Secrets"
description: "Levelrail SK1 Secrets is the secret keeper: secrets, rotation and the credential broker. Apps use secrets they never see."
"og:url": "https://docs.levelrail.com/products/sk1"
product: sk1
code: SK1
slug: sk1
motto: "Apps use secrets they never see."
---

Levelrail SK1 Secrets is the secret keeper: secrets, rotation and the credential broker. Use it to keep passwords and keys out of code, images and logs.

**Why SK1:** S for Secret, K for Keeper, and sk is already how developers write secret key.

## What it does

- Environment variables and secrets per app.
- Secret rotation and master key rotation.
- Secret references that point at a vault.
- A credential broker, so apps get short lived access.
- Secret scanning for leaked values.

## Try it

```bash
levelrail-cli secrets generate-master-key --out PATH
levelrail-cli apps env get web API_SECRET
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail IA2 Approvals](/products/ia2): identity, access and approvals
- [Levelrail DB1 Databases](/products/db1): the managed database service
- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback

## Guides

- [Environment variables and secrets](/environment-and-secrets)
- [Secret rotation policies](/secret-rotation)
- [Vault and OpenBao secret references](/vault-secret-references)
- [Credential broker](/credential-broker)
- [Master key rotation](/master-key-rotation)
- [Secret scanning](/secret-scanning)
