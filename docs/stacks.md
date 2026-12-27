---
title: "Stacks and GitOps"
tag: "Experimental"
description: Keep apps, databases and domains in git as a stack, review each change as a plan in the pull request, apply on merge, and roll back to any earlier revision.
"og:url": "https://docs.levelrail.com/stacks"
---

A stack is a named set of resources, such as apps, databases, domains and alert rules, that you describe in files in a git repository. A pull request shows what would change, merging applies it, and every apply is saved as a numbered revision you can compare, pin or roll back to.

Stacks sit on top of [platform as code](/platform-as-code). They use the same YAML documents and the same apply engine, so anything you can declare there can go into a stack.

<Warning>
**Experimental**

Stacks follow the `iac` switch, which is on by default and can be switched off in Settings, Beta features. See [Experimental features](/experimental-features).
</Warning>

## What a stack is

A stack has a name, the project it belongs to, and a few settings that a root token changes with `levelrail-cli stack settings`:

- **Prune**: whether the stack may delete resources it owns. Off unless you turn it on with `--allow-prune`.
- **Drift policy**: `warn` (default) or `lock`, set with `levelrail-cli stack settings NAME --drift lock`. See [Drift](#drift).
- **Require approval**: holds applies until another administrator approves them. See [Approvals](#approvals).
- **Pin**: when set, applies are refused except a rollback to the pinned revision. See [Pin](#pin).

The control plane keeps a ledger of the resources each stack owns, across all kinds. There is no state file to keep in the repository.

## Repository layout

Keep one folder per stack:

```text
infra/
  stacks/
    shop-staging/
      stack.yaml      the Stack document: project, prune
      apps.yaml
      domains.yaml
    shop-prod/
      stack.yaml
      apps.yaml
      domains.yaml
```

`stack.yaml` holds the `Stack` document. The CLI strips it before it sends the other files, and uses its `project` and `prune` fields as defaults. The other files hold the ordinary platform documents (`App`, `Domain`, and so on).

Promote a change to production with a pull request that edits `infra/stacks/shop-prod/`, usually the image tag. Review it like any other code change.

## The loop

1. **Pull request**: CI runs `stack plan` for each changed stack. The plan is posted as a comment with counts and field paths. Environment values are never shown (see [plan values](#plan-values)).
2. **Merge**: CI runs `stack apply` for the stack. The apply creates the next revision and records the git commit and the CI run URL on it.
3. **History**: each apply is a numbered revision. You can list them, look at the documents and result of one, and compare two.
4. **Rollback**: go back to an earlier revision if the new one is wrong.

Stacks use the CLI from CI, so any CI system works. The plan posted to a pull request is the same plan the CLI prints on your machine.

## CLI

```bash
levelrail-cli stack plan shop-prod -f infra/stacks/shop-prod
levelrail-cli stack apply shop-prod -f infra/stacks/shop-prod --yes
levelrail-cli stack history shop-prod
levelrail-cli stack diff shop-prod 12 --against 11
levelrail-cli stack rollback shop-prod 11 --yes
levelrail-cli stack pin shop-prod 12
levelrail-cli stack unpin shop-prod
```

`plan`, `show` and `diff` change nothing. `apply` writes a new revision when it changes something. `plan --exit-code` exits 2 when changes are pending. Run `levelrail-cli stack --help` for the full list, including `show-revision`, `reject`, `unlock` and `delete`.

**First apply.** A new stack needs a project. If the files hold a `Project` document (a `stack init` bundle does), the first apply creates that project and then the stack, provided the caller could create a project directly (the write ability). CI and stack-scoped tokens never create projects. Otherwise, or when the project is missing and cannot be created, apply and plan both answer 422 naming the project and how to create it. A first apply whose plan has zero resources (for example when the project filter dropped every document) is refused with a message listing what was dropped; no stack is created.

**Placeholders.** `${{ env.NAME }}` is replaced in env values and in `build.image`. Any `${{ ... }}` still present in a rendered field after that is rejected with a 422 naming the field.

**Delete.** `stack delete --mode destroy` deletes the apps the stack owns and keeps its databases and their volumes; the output lists them as `data kept`. Add `--delete-data` (API: `delete_data=true` on `DELETE /api/v1/stacks/{name}?mode=destroy`) to also delete the databases the stack owns and their data. It needs root or `write:sensitive`, is never the default, and is recorded in the audit entry.

## Start from a template

Five starter bundles ship inside the CLI. Copy one out, fill in the variables, review the plan, then apply:

```bash
levelrail-cli stack templates
levelrail-cli stack init web-app-postgres --dir infra/stacks/shop --set name=shop --set domain=shop.example.com
levelrail-cli stack plan shop -f infra/stacks/shop
```

| Template | What it creates |
| --- | --- |
| `web-app-postgres` | an app, a Postgres database injected as `DATABASE_URL`, and a domain |
| `worker-queue` | an app, a worker app and a Redis database |
| `static-site-cdn` | an nginx image app and a domain |
| `agent-app` | an app with a nightly scheduled job, a `data` volume, a database and secret references |
| `preview-env` | a small app and database for one pull request, named per PR |

Each bundle holds `stack.yaml`, the platform documents, a `README.md` and a `SECRETS.md` that lists secret names only. The variables are `name` (stack, project and app name), `domain` and `image`, set with `--set key=value`. `init` refuses a directory that is not empty unless you pass `--force`, and it never contacts the control plane. Bundles use prebuilt images, and `agent-app` declares one named volume (`data` at `/data`) that survives redeploys, so push your image before the first apply.

## Migrate into a stack

`levelrail-cli import config` and `levelrail-cli import platform` can write a stack instead of creating things, so a migration is a pull request you review before anything runs:

```bash
export APP_IMPORT_SOURCE_TOKEN=...   # a Heroku, Vercel or Render token, read only
levelrail-cli import platform heroku --emit stack --out infra/stacks/shop \
  --stack shop --image-repo ghcr.io/acme --db-version postgres=16
levelrail-cli stack plan shop -f infra/stacks/shop
```

The directory holds `stack.yaml`, `project.yaml`, `databases.yaml`, `apps.yaml`, `domains.yaml`, a `SECRETS.md` checklist and a `MIGRATION.md`. The same command with `import config [dir]` turns a `Procfile`, `app.json` or `vercel.json` into the same layout.

- **Secrets**: `SECRETS.md` lists secret names only. The documents reference them with `secretRef`, and you pass the values at apply time with `--secret`. A secret the source generated (an `app.json` `generator`) is marked so you create a fresh random value.
- **Images**: apply runs prebuilt images only. Apps that build from source get `--image-repo REGISTRY/NAMESPACE/APP:latest` and need that image pushed from your CI before the first apply.
- **Databases**: they are created empty and the data is copied separately. A connection variable (such as `DATABASE_URL` or `REDIS_URL`) that matches exactly one emitted database of its engine is written as `{ from: { database: NAME, field: url } }`, so the platform injects the value and nothing is set by hand. A variable that matches none or several stays a secret name in `SECRETS.md`.
- **Scheduled jobs**: source cron entries become `service.jobs`. A cron command that looks like it carries a credential is left out and listed in `MIGRATION.md` instead.
- **Not in the documents**: routes and redirects are listed in `MIGRATION.md`.
- **Proxy flags**: when the source sets force-HTTPS, websocket support, a redirect target or basic auth, `MIGRATION.md` lists each as a domain policy line for the app. Basic auth shows the user name only; the source password hash is never read, so set a new password on the domain. Domain documents cannot carry these settings yet.
- **Name clashes**: if Heroku and Vercel config both define `web`, both are emitted, the second as `web-vercel`.

## Ownership and prune

A stack owns the resources it created, and the resources it adopted. Prune deletes only owned resources that the files no longer declare. A resource that exists outside every stack makes the apply fail unless the apply sets `adopt`.

In the dashboard, the Stacks page lists apps and databases that no stack owns. Tick the ones you want and choose **Create stack from selected** to review the plan and put them under a new stack. Nothing is deleted. If the plan would change live resources, you confirm that first. If some env values are hidden from your account, the stack cannot be built there.

Deleting a compose App or a cloud resource also needs `--confirm-destroy <stack name>` on `stack plan` and `stack apply` (API: `confirm_destroy`); the value must equal the stack name, applies only to that run, and is never implied by `--yes`.

Prune is never turned on by a pull request. A `spec.prune` field in the `Stack` document or a `--prune` flag only asks for it (an explicit `--prune` or `--prune=false` on the command line always wins over `spec.prune`, so a pull request cannot turn prune on over a workflow input of `prune: false`). The apply is refused unless an administrator set `allow_prune` on the stack, so editing the files in git cannot widen what an apply deletes.

Domains listed inline on an `App` are owned too, as `Domain/<host>` entries in the ledger. A second stack that declares the same host is refused with a ledger conflict. Removing a host from the files prunes it like any other owned resource, and a prune is refused when the app that carried the host now belongs to another stack. A host that was only ever declared inline before this was recorded becomes owned the next time the stack applies.

Databases and projects are never pruned, because they hold data or other stacks' members.

Prune is also guarded against mass deletes. An apply that would delete more than `APP_STACK_PRUNE_MAX_COUNT` resources (default 10), or more than `APP_STACK_PRUNE_MAX_PERCENT` percent of the stack's resources (default 50), is refused. Review the plan, then send `allow_mass_prune` with the apply request to go ahead.

## Placement rules

An `App` may declare `spec.service.tolerations` and `spec.service.affinity`, with the same shape as `app.yaml`. A plan compares them with the stored rules of the app, and an apply saves them through the app update. A member the document leaves out is not managed and keeps its stored value. An empty `tolerations: []` or `affinity: {}` clears the stored rules. `export` writes both members, so an exported file plans clean against the app it came from.

## Node labels and taints

A `Node` document sets the labels and taints of a node that already joined, found by its display name:

```yaml
version: 1
kind: Node
metadata:
  name: worker-1
spec:
  labels: { zone: a }
  taints:
    - { key: gpu, value: "true", effect: NoSchedule }
```

The plan compares them with the stored ones and apply saves them through the node routes, which need a root token. A member the document leaves out is not managed; `taints: []` or `labels: {}` clears the stored set. A Node whose name matches no node, or more than one, is a plan error. Apply never creates, deletes or prunes a node, and removing the document leaves the node as it is. Nodes join through an enrollment token, and `export` does not write them yet. Database placement is not part of a stack, because the database API stores only a node selector.

A Node document that removes, revalues or loosens a taint whose key is listed in `nodes.protected_taint_keys` (case folded) is a plan error that names `allow_weaken`; pass `--allow-weaken` from a human root session to confirm it. Adding taints or making an effect stronger needs no confirmation, and a change that drops a taint fails closed when the list cannot be read.

The stack page lists the **CI jobs trusted to apply** it, where you can add or remove one. Issuer and subject identify the job, so avoid a wildcard subject that matches more than you mean. The page refreshes while a revision is applying or waiting.

## Runtime settings

`GET /api/v1/export?settings=true` (root only) writes one `Setting` document for each saved, non-sensitive setting, and skips credential keys with a warning. The file replans clean.

A `Setting` document declares one runtime setting, named by its registry key:

```yaml
version: 1
kind: Setting
metadata:
  name: heartbeat.job_max_attempts
spec:
  value: 5
```

The plan reads the setting through the runtime settings API and checks the value with the same validator as the API, so a value the dashboard would refuse is a plan error. Declaring a setting makes the saved value authoritative: a value that matches but only comes from the environment or the default plans an update that saves it, so a later env change does not move it. Apply saves through the same API. A restart-kind setting carries a warning that it takes effect after a restart; apply never restarts the control plane, and "not effective until restart" is a warning, not drift.

A setting that holds a credential is refused in files; set it from the dashboard or the CLI. A change that would weaken a security protection (a protection turned off, a duration shortened, a limit raised) is a plan error that names `allow_weaken`; pass `--allow-weaken` to `stack plan` and `stack apply` (human root session only, a token gets a 403). `reset: true` removes the saved value, and is refused the same way when the default is weaker. Removing the document keeps the saved value and only releases it from the stack. Settings belong in an install stack.

## Revisions

A revision stores the plan, the rendered documents (after `${{ env.NAME }}` values are filled in), the actor, the token used, the git repository, ref and commit, the CI run URL, the time, and the result of each item. Revision numbers start at 1 and increase by one for each apply to that stack.

Revisions never contain secret values. Only secret names are stored.

An apply or rollback that changes nothing does not create a revision. When the rendered documents equal the latest applied revision and live state already matches, the API answers 200 with `noop: true` and the existing latest revision, and the CLI prints "no changes, still at revision N". A merge that only edits text outside the declared resources therefore leaves history alone.

If an apply stops partway, the revision is marked `partial` and keeps the result of each item. The next apply picks up where it stopped. There are no transactions across resources, so a partial apply can leave the stack between two states until the next apply succeeds.

## Rollback

`stack rollback NAME N` takes the documents of revision N, plans them against live state, and applies them as a new revision. History is never rewritten, so the rollback appears as the newest revision.

Rollback restores the configuration only:

- **Secret values are not rolled back.** Set a secret again if the old value is needed.
- **Database contents are not rolled back.** A restored database definition does not undo data written since.

The plan for a rollback prints a warning about both.

## Approvals

Turn approval on with `levelrail-cli stack settings NAME --require-approval` (root only). An apply to a stack with approval required is stored as a `pending_approval` revision. Nothing is applied, and the API answers 202.

Another administrator approves or rejects it. The person who requested the apply can never approve their own revision.

```bash
levelrail-cli stack approve shop-prod 13 --secret DB_PASSWORD=env:SHOP_DB_PASSWORD
levelrail-cli stack reject shop-prod 13 --reason "wrong image tag"
```

Secret values are not stored with a pending revision, so the approver supplies them again. A pending request expires after `APP_STACK_APPROVAL_TTL` (default 24h). Approving is refused with a conflict if the live state changed since the plan.

## Pin

A pin freezes a stack. While it is set, an apply is refused unless it is a rollback to the pinned revision. Use it during an incident: pin the stack, change things by hand if you must, then fix the files in git and run `stack unpin`. The next plan shows what differs from git.

## Drift

Drift is a difference between live state and the files, usually from a hand edit in the dashboard or the CLI.

That includes an app's published ports and restart policy when the files declare them.

A drift checker plans each stack's latest applied revision against live state every `APP_STACK_DRIFT_INTERVAL` (default 15m). Set it to `0` to turn the checker off. It reads live state with a read-only system token that lives `APP_STACK_DRIFT_TOKEN_TTL` (default 2h) and is rotated in the last quarter of that time; stale ones left by an earlier process are revoked at startup. The checker only reads. It never applies a plan or changes a resource.

- **warn** (default): a drifted stack is recorded and raises an attention item, shown only to people who can read that stack.
- **lock**: recorded the same way, and manual changes to stack-owned apps, databases, domains, projects and environments get `409 stack_locked` naming the stack. Start, stop, restart, exec, builds, backups, cache purge and read-only checks still work. To change a locked resource, change the manifest and apply, or ask an admin. A root user can override one request with the header `X-Levelrail-Override-Stack-Lock: <stack>`; it is audited as `stack.lock_override` and CI or stack-scoped tokens cannot use it. If the ledger lookup fails, the request is allowed and a warning is logged. Forgetting or destroying a stack unlocks its resources.

## Tokens in CI

Create one token per job through the tokens API, setting the stack and the verbs it needs:

- A **plan** token, with `stack` set to the stack and `stack_verbs` set to `plan`.
- An **apply** token, with `stack` set to the stack and `stack_verbs` set to `apply`.

A stack-scoped token can reach only that stack's endpoints. During an apply it can also reach resources in the stack's ledger and project. Manifests that use `--secret`, create new projects, or change environment protection need a human token instead. A stack token also cannot create or update a `Pipeline`, because pipeline steps run commands with the app's secrets; apply those with a human token. An apply token can still change an app's image, so treat it like deploy access to the stack's apps. Approvals need a root token, so a CI token cannot approve.

Store each token as a CI secret, and give the apply token only to the protected branch and environment that deploys.

### Narrow verbs

Three more verbs each imply `apply` and must be granted by a root user:

| Verb | Stack scope | What it adds |
| --- | --- | --- |
| `node` | install only | Read nodes, and set labels and taints on nodes this stack already owns. |
| `setting` | install only | Read runtime settings, and set keys no other stack owns. |
| `placement` | project only | Read and set placement of apps and databases this stack owns. |

Granting a verb on the wrong scope is refused with 400, for tokens and for OIDC trusts alike. A trust mints these verbs only when it lists them, and it is held to the same rules as an apply trust. A stack token can never weaken anything: no `confirm_weakening`, no reset, no sensitive key, no adopting a node. Taint keys listed in the runtime setting `nodes.protected_taint_keys` (seeded by `APP_NODES_PROTECTED_TAINT_KEYS`, empty by default) are protected: a token cannot remove one, change its value or loosen its effect. Shortening that list is itself weakening.

## Values per environment

`levelrail-cli apply --values values/prod.yaml` (also `stack plan` and `stack apply`) reads a flat YAML map (`IMAGE_TAG: v1.4.2`) and fills the matching <span v-pre>`${{ env.NAME }}`</span> placeholders. Repeat the flag and the later file wins. Precedence is `--var`, then `--values`, then `--var-file`, then names allowed with `--allow-env`. Only scalar values are accepted, and only placeholders the manifests use are read. Keys that look like credentials (`*TOKEN*`, `*SECRET*`, `*_KEY*`) are refused, so use `--secret` for those; values are never printed. A missing value fails before anything is sent and names the placeholder.

## Plan values

A human plan prints `~ path: before -> after` for each changed field. Env vars, anything under `secrets` and keys that look like credentials (`*TOKEN*`, `*SECRET*`, `*PASSW*`, `*_KEY*`) show `(hidden)` instead of the value. Other values are cut at `APP_IAC_PLAN_VALUE_MAX` characters (default 120) and end in `...`. `stack plan -o json` carries the same trimmed values.

Placeholders also work in `replicas`, `resources.*`, `domains[]`, `tolerations[].value` and `labels.*`. The file is checked against the schema after the values are filled in, so <span v-pre>`replicas: "${{ env.REPLICAS }}"`</span> must render to a whole number. A wrong value fails with the field path and the variable name, never the value itself.

## Secrets

Manifests name secrets, they never contain values. Refer to a secret by name, for example `{ secretRef: DB_PASSWORD }`, and pass its value at apply time from the CI secret store:

```bash
levelrail-cli stack apply shop-prod -f infra/stacks/shop-prod --yes --secret DB_PASSWORD=env:SHOP_DB_PASSWORD
```

The value travels in the request over TLS. It is not written to a revision, a plan or a log. Non-secret settings can be passed with `--var` or allowed from the environment with `--allow-env`, as described in [platform as code](/platform-as-code#providing-values-safely).

To point at a secret that is already in the store, add `existing: true`: `{ secretRef: DB_PASSWORD, existing: true }`. The plan fails if the app has no secret with that name. Apply never writes, overwrites or deletes it, even when a value is passed with `--secret`.

## GitHub Action

The stack Action in `integrations/github-action/stack` plans on pull requests and applies on merge. The workflow, the secrets rule and the exit 2 meaning in apply mode are on [IaC in CI](/iac/ci).

## Status

Stacks are experimental in this release, behind `APP_EXPERIMENTAL=iac`. The file format, the revision fields and the CLI flags can still change. Pin your CLI to the same version as the control plane, and read the changelog before you upgrade either.
