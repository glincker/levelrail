---
title: "Projects, organizations, and environments"
description: Organize apps and databases into optional projects, organizations, and environments with shared configuration and deployment gates.
"og:url": "https://docs.levelrail.com/projects-and-organizations"
---

Group your apps and databases into projects, file projects under organizations, and tag apps with an environment (staging, production, and so on) so they share config and get deployment gates. All of it is optional: add structure when you need it.

## The model

Apps and databases are the things that actually run. Projects, organizations and environments are labels on top of them.

- A project groups apps and databases.
- An organization groups projects.
- An environment belongs to one project and is applied to apps (not databases). It carries shared env vars and can be marked protected.

An app or database can skip every level and belong to nothing, and nothing about how it runs depends on where it is filed. Deleting a project, organization or environment never deletes or disrupts what is filed under it. The members just become unlabeled again.

```mermaid
graph TD
  A["Organization (optional)"] -->|contains| B["Project (optional)"]
  B -->|contains| D["App / Database"]
  B -->|has| C["Environment (optional)<br/>staging, production, ..."]
  C -->|tags| D
```

Grouping is not an access boundary. Access is controlled by roles and IAM policies, which scope to individual resources and never to a project or organization. See [Identity and access](/identity-and-access).

Environments exist for the protected-environment gate, which guards deploy, rollback and promote. Databases have no such action, so only apps can be tagged with an environment.

## How the grouping actually works

Projects and organizations are addressed by ID, never by name. Project names are not unique on purpose, so a duplicate name is never rejected (unlike `POST /apps`).

### Moving resources between groups

Moving an app or database to a project, or an app to an environment, is a separate PUT call against the resource, not a field on create/update:

| Endpoint | Action |
| --- | --- |
| `PUT /api/v1/apps/{name}/project` | Move app to (or out of) a project |
| `PUT /api/v1/databases/{name}/project` | Move database to (or out of) a project |
| `PUT /api/v1/apps/{name}/environment` | Tag app with (or remove from) an environment |
| `PUT /api/v1/projects/{id}/organization` | File project under (or remove from) an organization |

An app that moves to another project leaves its old project's environment, and with it that environment's shared variables. A global environment stays. If the old environment is protected or the app is in a deploy freeze, move the app out of the environment first. Database moves keep their environment.

To remove a resource, pass an empty string: `"project_id": ""`.

All endpoints validate the target ID first, so a mistyped or deleted ID gets a 400, not a silent write. Like `PUT /apps/{name}/node` for node placement, they need only the `write` ability, not `root`, because this is an organizational edit, not an infrastructure change.

### Dashboard UX for moving

Moves happen from the resource's own Overview page, not from the project/environment page:

- An app's Overview page has "Move to project" and "Change environment" actions.
- A database's Overview page has a "Move to project" action.
- A project's detail page has a "Move to organization" action.

Project and environment detail pages are read-only for membership. They list what is filed there and link back to each member's Overview page to move it.

### Moving from the CLI

Moving is the same `PUT .../project` call as the first assignment. The change is immediate. An app in one of the old project's environments leaves that environment, so set a new one afterwards. A protected environment refuses the move with 409 until you move the app out of it, and a deploy freeze can block it too.

```bash
levelrail-cli apps set-project my-app proj_abc123
levelrail-cli databases set-project my-db proj_abc123
levelrail-cli apps clear-project my-app
levelrail-cli apps set-environment my-app env_prod123
```

On a team's page you can add several existing projects at once. Access then follows the new team, and members of the old team lose it.

The project export dialog can **Download .lrx**, the archive the import dialog asks for. It carries no secret values or volume data. You can also filter shared environment variables by name.

## Shared env var layering

Projects, organizations and environments can each hold shared env vars. These layer automatically into every app's effective environment. Each scope can hold a mix of plain and encrypted (secret) variables.

They stack in a fixed order, lowest to highest. [App integrations](/integrations) sit at the same tier as the shared layers, below the app's own env.

```mermaid
flowchart TD
  A["1. Organization env<br/>(plain + secret)"] -->|merged into| B["2. Project env<br/>(plain + secret)"]
  B -->|merged into| C["3. Environment env<br/>(plain + secret)"]
  C -->|merged into| D["4. App literal env"]
  D -->|overridden by| E["5. App secret env"]
  E -->|overridden by| F["6. Storage S3_* env"]
  F -->|overridden by| G["7. Database connection env<br/>(final)"]
  
  style G fill:#f0e8f8,stroke:#333,stroke-width:2px
```

### What an app actually sees

An app only sees the tiers that apply to it:

- **Organization tier**: only if app has `project_id` AND that project is filed under an organization.
- **Environment tier**: only if app has `environment_id`.
- **Project tier**: only if app has `project_id`.

An app with no project and no environment gets its own `env`/`secretEnv` (plus any storage/database env), unchanged from before.

### Secret-marked shared env vars

Any shared env var can be marked as a secret. Secret-marked variables are encrypted at rest using the same envelope-encryption path as per-app secrets (see [Security overview](/security#secrets-envelope-encryption)). Their values are never returned in plaintext from API endpoints or the dashboard; only the key name is shown.

From the CLI:

```bash
# Set at project scope
levelrail-cli shared-env set --scope project --id proj_abc123 DB_PASSWORD yourpassword --secret

# Set at organization scope
levelrail-cli shared-env set --scope organization --id org_xyz789 API_KEY secret-key --secret

# Set at environment scope
levelrail-cli shared-env set --scope environment --id env_prod123 SIGNING_KEY token --secret
```

### Where a shared variable is used

Removing a shared variable that apps still inherit is refused, and the error names those apps (apps you cannot read are only counted). An app that sets the same key itself, or gets it from a closer scope, does not count.

```bash
levelrail-cli shared-env usage --scope project --id proj_abc123 [KEY]
levelrail-cli shared-env delete --scope project --id proj_abc123 DB_PASSWORD --secret --force
```

The API is `GET /api/v1/{projects,organizations,environments}/{id}/env/usage`, and `?force=true` on the delete or full replace request removes the key anyway.

### Restarting the apps after a change

Without `--apply`, `shared-env set` and `shared-env delete` save the change and list the apps still running on the old value. With `--apply` they show the old value (never a secret) and the apps, ask for confirmation (`--yes` skips it), then restart those apps one at a time and wait for each to be healthy (`--timeout`).

```bash
levelrail-cli shared-env set --scope project --id proj_abc123 LOG_LEVEL info --apply
levelrail-cli shared-env delete --scope project --id proj_abc123 OLD_FLAG --force --apply
```

- The run stops at the first app that does not come back healthy and lists the ones it did not restart.
- Stopped apps, protected apps and apps in a protected environment are skipped. A refused restart (for example by a disruption budget) is reported and the run continues.
- Apps that override the key are not restarted. Apps you cannot read are only counted.
- A restart also applies any other pending change of that app. Build-time values such as `NEXT_PUBLIC_` and `VITE_` keys need a redeploy instead.

In the dashboard, saving plain shared variables lists the apps that use a changed or removed key and offers **Restart one at a time**. It follows the same rules. Keep the page open until it finishes: leaving it stops the run after the current app. Shared secrets are not covered yet.

From the API:

```bash
# Set a secret at project scope
curl -X PUT https://control-plane/api/v1/projects/proj_abc123/env/secrets/DB_PASSWORD \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"value":"yourpassword"}'

# List secret keys at project scope (values never returned)
curl https://control-plane/api/v1/projects/proj_abc123/env/secrets \
  -H "Authorization: Bearer $TOKEN"

# Delete a secret-marked var
curl -X DELETE https://control-plane/api/v1/projects/proj_abc123/env/secrets/DB_PASSWORD \
  -H "Authorization: Bearer $TOKEN"
```

The same pattern applies for organizations and environments: use `/organizations/{id}/env/secrets/*` and `/environments/{id}/env/secrets/*` respectively.

When an app runs, secret-marked shared env vars are injected at container creation time the same way per-app secrets are (never persisted to container inspect or env listings). Changing a secret's value rolls apps forward the same way changing a per-app secret does: set the new value, and the app restarts on the next reconciliation pass or manual restart.

### Comparing env vars across environments

`GET /api/v1/projects/{id}/environments/compare?a={envId}&b={envId}` diffs two of a project's environments: which keys only one side has, and which plain keys both sides have with different values. Each side's `env` list is the same organization-then-project-then-environment resolved effective set described above, so the diff reflects what an app tagged with that environment would actually see, not just that environment's own raw rows.

A secret-marked key never shows a value, on either side. One present on only one side is still reported (so you know a secret was added or removed), but one present on both sides is reported with status `masked` rather than `changed` or `same`: this control plane cannot tell whether the two differ without decrypting them, so it never guesses. A plain key present on both sides with the identical value isn't reported at all, since there's no drift to surface.

```bash
curl "https://control-plane/api/v1/projects/proj_abc123/environments/compare?a=env_staging&b=env_prod" \
  -H "Authorization: Bearer $TOKEN"
```

From the CLI:

```bash
levelrail-cli apps environments env-diff proj_abc123 env_staging env_prod
```

In the dashboard, the "Compare" action on a project's Environments panel, or on an environment's own detail page, opens a picker for two environments and shows the same diff table.

## Project-wide pause, resume, and restart

### Stop and start

`POST /api/v1/projects/{id}/stop` and `.../start` act on every app and database filed under the project:

- Stop sets each member's `suspended` flag to `true`
- Start clears it

Same effect as `POST /apps/{name}/stop` (or database equivalent) applied project-wide. Like single stop/start, this only flips the desired-state flag. Reconcilers actually stop/start containers on their next pass.

### Restart (apps only)

`POST /api/v1/projects/{id}/restart` forces every app under the project to recreate its running container with no image change (a fresh `restart_nonce`, the same mechanism as `POST /apps/{name}/restart` on one app).

Databases have no bulk restart endpoint at this scope.

### Partial success handling

All three endpoints attempt every member independently and never abort on one failure. The response reports successes and failures:

```json
{
  "succeeded_apps": ["api", "worker"],
  "succeeded_databases": ["main-postgres"],
  "failed_apps": ["flaky-app"]
}
```

One bad resource does not block the rest.

### Dashboard

The project detail page shows:

- "Stop project" / "Start project" pair (always both buttons, not a toggle)
- "Restart all" button (disabled when the project has no apps)

Neither requires a confirm dialog. Stopping is not destructive (desired state survives), and restart is non-destructive, the same as restarting a single app.

## Protected environments

An environment created with `protected: true` requires explicit `confirm: true` on actions that change what a tagged app runs:

- `POST /apps/{name}/deploys` (deploy)
- `POST /apps/{name}/promote` (promote to another environment)
- `POST /apps/{name}/deploys` with an older image tag (rollback; no separate endpoint)

Without `confirm: true`, the server rejects the request with a 409 and names the environment:

```json
{
  "error": "environment \"production\" is protected; set confirm: true to proceed"
}
```

The check fails open: apps with no environment, or tagged with unprotected environments, always pass. Stale or deleted `environment_id` references are treated as "not protected" rather than blocking.

### CLI

All three commands take a `--confirm` flag:

```bash
levelrail-cli apps deploy my-app --image registry.example.com/org/app:v2 --confirm
levelrail-cli apps rollback my-app --image registry.example.com/org/app:v1 --confirm
levelrail-cli apps promote my-app --to env_prod123 --confirm
```

Leaving out `--confirm` does not fail. The client catches the 409, prints the server message and prompts on stdin: `Type "yes" to proceed:`. In a non-interactive script (EOF or anything but "yes"), the original 409 stands.

### Dashboard

The deploy/rollback/promote flow shows an amber warning box. Check the checkbox "I understand and want to proceed." to enable the button (same pattern as Redis's no-auth warning).

Toggle `protected` on the environment detail page, which calls `PATCH /api/v1/environments/{id}`. That is the only field the endpoint changes.

## The dev, staging and production ladder

`POST /api/v1/projects/{id}/environments/ladder` creates `dev`, `staging` and `production` for a project in that promotion order. Production is protected, so a promotion into it waits for approval like any protected deploy. Names the project already has are kept (an older environment with no sort order is slotted into its place), so calling it again changes nothing. The Environments panel has a **Set up dev, staging, production** button and the CLI has `levelrail-cli apps environments ladder <project-id>`.

`apps promote <app> --to next` moves the app's image to the environment after the one the app is tagged with. The image is applied by the digest its last successful deploy recorded, so nothing is rebuilt, and the approval for a protected target pins that digest. It fails with a message when the app has no environment, the environment is last in the order, or no app is tagged with the next one. Nothing is created for you.

## Promotion history and undo

Every promotion into an environment is recorded with who ran it, the source environment, each app's image and digest before and after, and the approval that released it. `GET /api/v1/environments/{id}/promotions?limit=&cursor=` lists them newest first, `levelrail-cli environments promotions <env>` prints the same, and the environment page shows them with an Undo action.

`POST /api/v1/environments/{id}/promotions/{promotionId}/undo` re-promotes each app's previous image from that record. Send `dry_run: true` first (`--dry-run` on `levelrail-cli environments undo-promotion <env> <id>`) to see the per-app plan. Undo runs the same gates as a promote: a protected environment needs `confirm: true` and raises approvals instead of deploying, deploy freezes and image signature rules apply, and an `Idempotency-Key` applies a retried request once. A promotion that was already undone, or whose apps have since moved to another image, answers 409 with the reason.

## Promote and clone dialogs

"Promote to..." on an app page loads `GET /api/v1/apps/{name}/promote/preview` and shows the plan before you confirm: the image change, replicas, resources and health differences, and the env key names that would be added, removed or differ (values are never shown). Tick "Also apply the env key changes" to send `include_env`. If the source is unhealthy or its last deploy failed, the blockers are listed and "Promote anyway" sends `force`. Promotion honors deploy freeze windows: while the target is frozen the dialog requires an override reason (`override_freeze` and `override_reason`, also `--override-freeze` and `--override-reason` on the CLI), and into a protected environment it still becomes a pending approval.

"Clone" on an app page shows what a clone copies and what it leaves behind (`GET /api/v1/apps/{name}/clone/preview`). Secret values are copied only if you tick the box, re-encrypted for the clone and never displayed (needs `read:sensitive`); domains are not copied unless you opt in to derived names. A clone never starts a deploy, so freeze windows and approvals apply when you first deploy it. Cloning does not attach or copy databases.

## Cloning an environment

`POST /api/v1/environments/{id}/clone` copies a whole environment: every app tagged with it, plus its own shared env vars, into a brand-new environment in the same project. This is not the same as `POST /apps/{name}/promote`, which only moves one app's image tag onto an existing sibling app. Cloning creates new apps and a new environment from scratch and deploys them through the normal reconcile path, the same as creating an app through the API.

`GET /api/v1/environments/{id}/clone/preview?new_environment_name={name}` shows what a clone would create without applying it: each tagged app's suggested new name, current image, current domains (which will not be copied), declared secret env var names, and scheduled task count, plus the source environment's own shared env var keys.

### What's copied, regenerated, or dropped

| Copied verbatim | Regenerated | Dropped (opt back in explicitly) |
| --- | --- | --- |
| Image, port, bind address, env vars, command/entrypoint, pull policy, registry credential | App name (`desired_services.name` is globally unique, so cloning "api" always needs a new name) | Domains (a domain can only belong to one service; assign new ones via the clone request or afterward) |
| Resources, health checks, hooks, egress policy, labels, strategy/replicas | Docker volume names (rewritten from the old app name's prefix to the new one; volumes start empty, no data is copied) | Host port pins (would collide with the source) |
| Storage target, log drain, auto-rollback flag, exec-enabled flag, scheduled tasks | | Database attachments and app.yaml database env references (databases aren't cloned) |
| Secret/vault env **declarations** (names and required flags, not values) | | Git build source and node placement |
| Secret **values**, per-app and environment-shared alike | | Off by default; every declared secret is created with no value (same as a brand-new required secret) unless the request sets `copy_secret_values: true` |

This matches promotion between environments: config crosses freely, and secret plaintext only on explicit opt-in.

### Request shape

```json
POST /api/v1/environments/env_src123/clone
{
  "new_environment_name": "staging-eu",
  "copy_secret_values": false,
  "apps": [
    { "source_app": "web", "new_name": "web-eu", "domains": ["web-eu.example.com"] }
  ]
}
```

`apps` is optional per source app: omit an entry entirely and that app clones under its own auto-suggested name (`<source>-<slugified new environment name>`) with no domains assigned. Only list apps whose default name or domain assignment needs to change.

A name collision with an existing app (auto-suggested or explicit) fails the whole request with `409 Conflict` before anything is written; nothing is partially created because of a name clash. A requested domain already claimed by another service (including the source app itself) fails the same way, the same conflict a duplicate domain assignment anywhere else in the platform returns.

### CLI

```bash
levelrail-cli apps environments clone-preview <id> --new-name NAME [flags]
levelrail-cli apps environments clone <id> --new-name NAME \
  [--app-rename SOURCE=NEWNAME ...] [--domain SOURCE=domain1,domain2 ...] \
  [--copy-secret-values] [flags]
```

### Dashboard

The environment detail page has a "Clone environment..." button next to the protected toggle and delete action, opening a clone dialog. It shows the same preview as the API (suggested names, domains not copied, secret/scheduled-task counts), lets you override a name or assign domains per app, and has an explicit "Also copy real secret values" checkbox that defaults unchecked.

## Cloning a project

`POST /api/v1/projects/{id}/clone` (CLI: `levelrail-cli apps projects clone <name> --to <new> [--env ENV] [--dry-run]`) copies a project, or one environment of it, into a new project. Body: `{"name", "environment"?, "include": {"env_vars", "domains": "none|placeholder", "settings"}, "dry_run"}`. It needs the same ability as creating a project.

- Copied: app image and port, plain env vars, and with `settings` the other app settings (health, resources, hooks, labels, dependencies between the cloned apps). A taken project or app name gets a numeric suffix, and apps are named `<app>-copy`.
- Never copied: secret values (a secret-looking env var becomes a secret key with no value and is listed under `secret_keys_needing_values`), volumes and their data, database and vault links, host ports, file mounts, log drains and live domains. `placeholder` gives each app an unroutable stand-in domain (`APP_PROJECT_CLONE_PLACEHOLDER_DOMAIN`).
- Cloned apps are created stopped. A dry run returns the plan and changes nothing. `APP_PROJECT_CLONE_MAX_APPS` caps the apps per clone (default 50).

## Checking and copying a project setup

The project page has a "Project setup" card. It lists what the project is missing, or has differently from a project you pick, why that matters and the command for it. It reads only.

```bash
levelrail-cli projects setup-check <project> [--like <other>]
levelrail-cli projects copy-setup <from> <to> [--dry-run] [--yes]
levelrail-cli projects repair-webhooks <project> [--dry-run] [--yes]
```

- Checked: project and environment quotas, environment defaults and protection, the default environment, artifact retention, the image scan and signing policies, and the git webhook of each app. Environments are matched by name. A quota of 0 follows the instance default. When a part cannot be read the check says so and the command exits non-zero.
- Webhooks: a missing or failed registration can be repaired. A rejected latest delivery, a broken git connection and an unreachable public URL are reported only. A hook already there on GitHub quick connect, GitLab, Bitbucket or Azure DevOps is left alone and reported as not proven, so check its secret and events at the provider. The command exits non-zero for that, and when an app cannot be read. A hook that was disabled on the git provider's side is not detected.
- Copy: the plan shows each setting now and after, names every limit it raises and says when a new quota is below current use. After one confirmation each setting is read again, written once and reported. A write with no clear answer is read back, never sent again.
- Never copied: secrets, env vars, members, tokens and trusted signing keys. Missing environments are not created. A protection is never switched off or weakened, the stricter value is kept, and with one side unset the current value stays. Lower artifact retention deletes older artifacts.

## Dashboard pages

| Page | What's there |
| --- | --- |
| `/projects` | Virtualized list of all projects with "New project" dialog |
| `/projects/$id` | Project name, organization, environments (create/delete inline), stop/start/restart/delete actions, member apps and databases (client-filtered) |
| `/projects/$id/environments/$envId` | Environment's protected toggle, clone-environment dialog, shared env var editor, sibling environment links, apps tagged with it |
| `/settings/organizations` | List of all organizations with "New organization" dialog |
| `/organizations/$id` | Organization name, shared env var editor, projects filed under it (client-filtered from API) |
| App/Database Overview | "Move" (project) and "Change" (environment for apps only) actions to reassign membership |

File a project into an organization from the project detail page, not from the organizations list.

## API reference

| Method | Path | Ability |
| --- | --- | --- |
| `GET`, `POST` | `/api/v1/projects` | `read`, `write` |
| `GET`, `DELETE` | `/api/v1/projects/{id}` | `read`, `write` |
| `POST` | `/api/v1/projects/{id}/stop`, `/start`, `/restart` | `deploy` |
| `GET` | `/api/v1/projects/{id}/topology` | `read` |
| `PUT` | `/api/v1/projects/{id}/organization` | `write` |
| `GET`, `POST` | `/api/v1/organizations` | `read`, `write` |
| `GET`, `DELETE` | `/api/v1/organizations/{id}` | `read`, `write` |
| `GET`, `POST` | `/api/v1/projects/{id}/environments` | `read`, `write` |
| `GET` | `/api/v1/projects/{id}/environments/compare?a=&b=` | `read` |
| `PATCH`, `DELETE` | `/api/v1/environments/{id}` | `write` |
| `GET` | `/api/v1/environments/{id}/clone/preview` | `read` |
| `POST` | `/api/v1/environments/{id}/clone` | `deploy` |
| `PUT` | `/api/v1/apps/{name}/project`, `/api/v1/databases/{name}/project` | `write` |
| `PUT` | `/api/v1/apps/{name}/environment` | `write` |
| `GET`, `PUT` | `/api/v1/{projects,organizations,environments}/{id}/env` | `read`, `write` |
| `GET` | `/api/v1/{projects,organizations,environments}/{id}/env/all` | `read` (plain and secret-marked vars combined) |
| `GET` | `/api/v1/{projects,organizations,environments}/{id}/env/secrets` | `read` (secret keys only) |
| `PUT`, `DELETE` | `/api/v1/{projects,organizations,environments}/{id}/env/secrets/{key}` | `write` |
| `POST` | `/api/v1/apps/{name}/deploys`, `/promote` | `deploy` (`confirm: true` if the environment is protected) |
| `GET` | `/api/v1/apps/{name}/promote/preview` | `read` |

## CLI

```bash
# Projects
levelrail-cli apps projects create --name NAME [flags]
levelrail-cli apps projects list [flags]
levelrail-cli apps projects get <id> [flags]
levelrail-cli apps projects delete <id> [flags]
levelrail-cli apps projects stop <id> [flags]
levelrail-cli apps projects start <id> [flags]
levelrail-cli apps projects restart <id> [flags]
levelrail-cli apps projects env-get <id> [flags]
levelrail-cli apps projects env-set <id> --var KEY=VALUE [--var KEY=VALUE ...] [flags]

# Organizations
levelrail-cli apps organizations create --name NAME [flags]
levelrail-cli apps organizations list [flags]
levelrail-cli apps organizations get <id> [flags]
levelrail-cli apps organizations delete <id> [flags]
levelrail-cli apps organizations set-project <project-id> <org-id> [flags]
levelrail-cli apps organizations clear-project <project-id> [flags]
levelrail-cli apps organizations env-get <id> [flags]
levelrail-cli apps organizations env-set <id> --var KEY=VALUE [--var KEY=VALUE ...] [flags]

# Environments
levelrail-cli apps environments create <project-id> --name NAME [--protected] [flags]
levelrail-cli apps environments list <project-id> [flags]
levelrail-cli apps environments update <id> --protected=true|false [flags]
levelrail-cli apps environments delete <id> [flags]
levelrail-cli apps environments env-get <id> [flags]
levelrail-cli apps environments env-set <id> --var KEY=VALUE [--var KEY=VALUE ...] [flags]
levelrail-cli apps environments clone-preview <id> --new-name NAME [flags]
levelrail-cli apps environments clone <id> --new-name NAME \
  [--app-rename SOURCE=NEWNAME ...] [--domain SOURCE=D1,D2 ...] [--copy-secret-values] [flags]

# Shared environment variables (projects, organizations, environments)
levelrail-cli shared-env list --scope project|organization|environment --id ID [flags]
levelrail-cli shared-env set --scope project|organization|environment --id ID <key> <value> [--secret] [flags]
levelrail-cli shared-env delete --scope project|organization|environment --id ID <key> [--secret] [--force] [flags]
levelrail-cli shared-env usage --scope project|organization|environment --id ID [key] [flags]

# Moving apps/databases
levelrail-cli apps set-project <name> <project-id> [flags]
levelrail-cli apps clear-project <name> [flags]
levelrail-cli databases set-project <name> <project-id> [flags]
levelrail-cli databases clear-project <name> [flags]
levelrail-cli apps set-environment <name> <environment-id> [flags]
levelrail-cli apps clear-environment <name> [flags]

# Deploy/rollback/promote against a protected environment
levelrail-cli apps deploy <name> --image IMAGE [--confirm] [flags]
levelrail-cli apps rollback <name> --image IMAGE [--confirm] [flags]
levelrail-cli apps promote <name> --to ENVIRONMENT_ID [--target NAME] [--confirm] [--preview] [flags]
```

## Limits

- Grouping is not a permission boundary. Roles and IAM policies scope to individual resources, never to a project or organization.
- Resource limits per team or project are covered in [Team and project quotas](/team-and-project-quotas).
- There is no bulk move. Move apps and databases between projects or environments one at a time.
- Databases cannot be tagged with an environment, because the protected-environment gate only guards deploy, rollback and promote.
- There is no per-project or per-organization audit view. Changes appear in the generic audit log (`GET /api/v1/audit-log`).
- `GET /api/v1/projects/{id}/apps` and `GET /api/v1/projects/{id}/databases` list one project's members (CLI: `apps projects apps <id>` and `apps projects databases <id>`). There is no membership listing for organizations; filter `/projects` by `org_id`.

## Next steps

<CardGroup cols={2}>
<Card title="Deploying apps" href="/deploying-apps">

The apps being grouped, plus promote and clone.

</Card>
<Card title="Managing databases" href="/managing-databases">

The databases being grouped.

</Card>
<Card title="Project topology graph" href="/service-topology-graph">

A project's apps, databases and volumes as a diagram.

</Card>
<Card title="Identity and access" href="/identity-and-access">

Roles and per-resource policies.

</Card>
</CardGroup>
