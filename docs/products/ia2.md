---
title: "Levelrail IA2 Approvals"
sidebarTitle: "IA2 Approvals"
description: "Levelrail IA2 Approvals is identity, access and approvals. Who can do what, and who approved."
"og:url": "https://docs.levelrail.com/products/ia2"
product: ia2
code: IA2
slug: ia2
motto: "Who can do what, and who approved."
---

Levelrail IA2 Approvals is identity, access and approvals. Use it to decide who may do what, and to keep a record.

**Why IA2:** One I and two A's, for Identity, Access and Approvals, read like EC2.

## What it does

- Teams, roles and IAM policies.
- Single sign-on with OIDC and SAML.
- Deploy approvals and deploy policies.
- API tokens with expiry and rotation.
- A hash-chained audit log.

## Try it

```bash
levelrail-cli roles list
levelrail-cli tokens create --name ci-agent --preset deployer --agent "Claude Code"
levelrail-cli audit-log --since 24h
```

Run `levelrail-cli <command> -h` for the flags of any command.

## Works with

- [Levelrail SK1 Secrets](/products/sk1): the secret keeper: secrets, rotation and the credential broker
- [Levelrail AP1 Apps](/products/ap1): the app platform: git push deploys, previews, pipelines and rollback
- [Levelrail OC1 Console](/products/oc1): the dashboard, CLI, desktop app and AI assistant surfaces

## Guides

- [Identity and access: users, roles, and IAM policies](/identity-and-access)
- [Teams and roles](/teams-and-roles)
- [Access control](/access-control)
- [OAuth and OIDC single sign-on](/sso-oidc)
- [SAML single sign-on](/sso-saml)
- [Chat-interactive deploy approvals](/chat-deploy-approvals)
- [Deploy policies](/deploy-policies)
- [Token expiry and rotation](/token-expiry-and-rotation)
- [Audit log](/audit-log)
