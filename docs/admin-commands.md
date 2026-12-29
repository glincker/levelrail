---
title: "Admin commands: limits, policies, mail and pairing codes"
sidebarTitle: "Admin commands"
description: "Set limits on teams, projects and environments, check access policies, manage mail templates and revoke pending pairing codes from the CLI."
"og:url": "https://docs.levelrail.com/admin-commands"
---

## Limits

Cap what a team, project or environment can use.

```bash
levelrail-cli limits team-show <team-id>
levelrail-cli limits team-set <team-id> --set max_apps=10 --set max_databases=5
levelrail-cli limits team-clear <team-id>
```

The same verbs exist for `project-` and `environment-`. Keys are `max_apps`, `max_databases`, `max_memory_mb`, `max_cpu` and `max_previews`. A set replaces the whole limit record, so pass every limit you want to keep. See [quotas](/team-and-project-quotas).

`limits bootstrap-show` and `limits bootstrap-set` control the size and count limits of [node bootstrap scripts](/node-bootstrap-scripts).

## Policy tools

```bash
levelrail-cli policy-tools versions <policy-id>
levelrail-cli policy-tools render <template-id> --set key=value
```

`validate`, `preview` and `match` check a policy document, a proposed change or a resource pattern. Their inputs are structured JSON, so call `POST /api/v1/iam/policies/validate`, `/api/v1/iam/preview` or `/api/v1/iam/resources/match` for those.

## Mail tools

```bash
levelrail-cli mailtools template-versions <key>
levelrail-cli mailtools template-restore <key> <version>
levelrail-cli mailtools template-test <key> --set to=you@example.com
levelrail-cli mailtools alert-email-show
```

`system-rotate` rotates the system email key and `system-disable` turns built-in system email off.

## Pairing codes

```bash
levelrail-cli pairings list
levelrail-cli pairings revoke node <id>
```

Lists pending CLI, mobile and node codes (`cli`, `mobile` or `node`) so you can revoke one that leaked. Code values are never shown. Needs a root token.
