---
title: "Rehearsed releases"
description: "Require a passed restore of the newest database backup before a release, and try a migration on a throwaway copy of the database first."
"og:url": "https://docs.levelrail.com/rehearsed-releases"
---

A rehearsed release is one whose database backup was restored, and checked, shortly before it went out. This feature is **beta**: it has not had a run on a real host yet.

## Turn it on

The rule is `require_rehearsal`, one of the [deploy rules](deploy-policies.md). It is off until you set a mode for it, in the dashboard or through the deploy rules API. The window is optional. Without one, the setting `policy.rehearsal_window_hours` applies (default 168 hours).

## What it covers

- Apps linked to a managed SQL or MongoDB database. An app with no such database is unaffected.
- The newest finished restore drill of each database must have restored it (`restore_ok`) inside the window. A drill of an earlier database with the same name does not count.
- Anything that cannot be read refuses the release.
- Databases backed up only to a local or node target cannot be drilled, so the rule refuses them.
- An IaC plan and preflight only warn. The deploy itself refuses.

## Rehearse before you deploy

```bash
levelrail-cli apps rehearse web --from-backup
```

Add `--database NAME` when the app is linked to more than one. This restores the newest backup into a throwaway server with no network. It runs no migration and no app code, and the live database is not touched. A person has to start it: agent tokens are refused.

## Try the migration itself

A separate rehearsal runs the migration command against a temporary copy of the database. It reports the exit code, the output and the duration. The schema diff is **PostgreSQL only**. It is started by hand and does not satisfy or enforce the rule above. See [Rehearse on a copy of the database](migration-safety-check.md#rehearse-on-a-copy-of-the-database) for what it needs and how the copy is isolated.
