---
title: "Service template catalog"
description: Deploy ready-made services from the built-in template catalog, save your own apps as templates, and see how templates, Compose and static sites relate.
"og:url": "https://docs.levelrail.com/templates-and-registry"
---

A template is a curated Docker Compose file for a well-known service (n8n, Gatus, a Postgres-backed app, a local LLM runtime). Deploying one fills in a Compose body for you and sends it through the same endpoint as `levelrail-cli apps deploy-compose`. There is no separate template deploy path, so a template-deployed app behaves like any other Compose app.

Some templates also come with an install manifest: a short list of settings (generated secrets, values with defaults, required values) and the services you can put behind a domain. Their template page shows an **Install** form, and `levelrail-cli templates install <id>` does the same from the CLI. See [Compose apps](/compose-apps#templates).

**What is verified.** Catalog entries are shape tested, a live fleet of 16 templates deploys in CI, and on 2026-12-12 the OpenClaw and Hermes templates ran on a real test server. Most other entries have no recorded real-engine pass yet and the catalog marks those as preview. See [Feature status](/feature-status) for the evidence.

This page covers how to deploy templates, how `$SERVICE_...` variables work, and how to save your own apps as templates. To see what is in the catalog, read the [template catalog](/template-catalog). The seven multi-service wiring examples are described in [Starter kit templates](/templates).

## Deploy a template

<Tabs>
<Tab title="Dashboard">

Open **Apps**, choose **New app**, then **Browse templates**. Search by name, slogan or category, or pick a category. Selecting a card pre-fills the app name (the template ID) and an editable Compose body. Review it, replace any `$SERVICE_...` token you want to set yourself, and deploy. The result lists each deployed service with a link to its app page.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli templates list
levelrail-cli templates get gatus
levelrail-cli templates deploy gatus --name my-status-page
```

`templates deploy` fetches the template's Compose body and makes the same call as `apps deploy-compose`. The name defaults to the template ID, so pass `--name` to deploy the same template twice. This is equivalent:

```bash
levelrail-cli templates get gatus --output json | jq -r .compose > gatus.compose.yaml
levelrail-cli apps deploy-compose my-status-page --file gatus.compose.yaml
```

</Tab>
<Tab title="API">

```bash
curl -H "Authorization: Bearer $TOKEN" https://levelrail.example.com/api/v1/service-templates
curl -X POST -H "Authorization: Bearer $TOKEN" https://levelrail.example.com/api/v1/service-templates/gatus/deploy
```

The list omits Compose bodies to stay small; `GET /api/v1/service-templates/{id}` returns one entry in full. The one-click `deploy` route refuses a template that still needs configuration (see below) with a `409`.

</Tab>
</Tabs>

A Compose document becomes one app with one service per Compose service, each reconciled independently.

### Keep a trial deployment

An app started with the one-click **Deploy now** route is a trial: its pages show a banner offering **Stop & delete**. To keep it instead, choose **Keep this app** in that banner. The dialog says what changes (the app stops being flagged as throwaway and shows like any other app, with every service of the same app; nothing restarts) and lists what a permanent app should have, each with its current status and a link: a custom domain, a backup schedule for its volumes, an alert rule, and a project and environment. From the CLI, `levelrail-cli apps keep <name>`; from the API, `POST /api/v1/apps/{name}/keep` (`write` ability, audited). Keeping an app twice answers the same result; an app that never was a trial answers `409`.

## How templates are defined

The built-in catalog is compiled into the control plane binary and served from memory: there is no catalog table and no admin screen. Adding or changing a built-in template means shipping a new control plane build. New entries are two files under `internal/catalog/manifests/<id>/`, described in [Add a template](/add-a-template). Each entry has an ID, name, slogan, category, documentation link, a Compose body, and two optional hints:

- Recommended memory: a static hint shown as a badge (for example "~6 GiB RAM recommended"). It is a rule of thumb and is not checked against any node's free memory. When you deploy a template, the container memory limit is set to twice this value so the app has headroom for peaks; you can change it under Resources.
- Requires GPU: the entry reserves an NVIDIA GPU through `deploy.resources.reservations.devices`. It needs a node with a GPU and the NVIDIA container runtime; see [AI models](/ai-models#gpu-nodes).

Only the `resources.reservations.devices` and `replicas` keys of a Compose `deploy:` block are read. Other Swarm-only keys are reported rather than silently ignored.

### Magic variables

Templates use `$SERVICE_<KIND>_<NAME>` tokens in place of literal secrets. At deploy time:

- `PASSWORD`, `USER`, `BASE64`, `HEX`, `REALBASE64` and `BASE64BYTES` tokens are generated and stored as secrets. Every reference to the same name gets the same value, so an app and its database agree on `$SERVICE_PASSWORD_DB`. A generated value is never written into the stored Compose body.
- `BASE64BYTES` is standard padded base64 of N random bytes (default 32), written `$SERVICE_BASE64BYTES_<N>_<NAME>`. There is no prefix option: a framework key such as a Laravel `APP_KEY` is composed as `base64:$SERVICE_BASE64BYTES_32_APPKEY`. `BASE64` and `REALBASE64` instead produce N characters, not N bytes.
- `$SERVICE_FQDN_<NAME>` resolves to the service's own assigned domain as a bare host, and `$SERVICE_URL_<NAME>` to `https://` plus that host. The suffix is ignored: both always mean this service's own domain. With no domain assigned, write a default such as `${SERVICE_URL_APP:-http://localhost:5678}`. Adding, changing or removing a domain re-renders these values and recreates the service.
- Any token written with a default (`${SERVICE_FOO:-value}`) uses that default.

### Start order with depends_on

`depends_on` is honoured in list and map form. A service is created only after its dependencies are ready:

- `service_started` (and the list form): a container of the dependency is running.
- `service_healthy`: the dependency's health check has passed. The dependency needs a `healthcheck`; shell-less images cannot use `CMD-SHELL`, use `CMD` with the binary's own check.
- `service_completed_successfully`: the one-shot dependency exited 0. A nonzero exit fails the deploy and names the dependency.

Cycles are rejected at import with the path. A dependency that is not ready within the runtime setting `compose.depends_on_timeout` (default 120s, 5s to 1h, env seed `APP_COMPOSE_DEPENDS_ON_TIMEOUT`, applies live) fails the service with the dependency's name; it still starts if the dependency comes up later. Services without `depends_on` start as before. Recreating one member does not wait for dependencies that are already up.

### Variable interpolation in env values

Environment values (not `command:` or `healthcheck:`, which the container shell expands itself) accept the standard compose forms for variables the app knows. The scope is exactly the plain env keys already saved on the app's own services (set with `apps env set` or the Env tab, merged across its services). It never includes the control plane's own environment, another app's env, or secret-typed values, which stay out of plain desired state. A template's install-form values are written into the compose body at render time, so they need no lookup. The stored revision keeps the original `${...}` text, so the next deploy re-resolves it against the then-current env:

- `${VAR}` the value; `${VAR:-d}` the default when unset or empty; `${VAR-d}` the default only when unset.
- `${VAR:+alt}` and `${VAR+alt}` the alternative when set; `${VAR:?msg}` and `${VAR?msg}` fail the import with `msg` when missing.
- `$$` is a literal `$`.

```yaml
environment:
  DB_PASSWORD: ${DB_PASSWORD:?set a database password}
  PORT: ${PORT:-8080}
```

With `DB_PASSWORD` missing from the app env the deploy fails with `set a database password`; once it is set, the next deploy uses it. Messages and warnings name variables only, never values.

A plain `${VAR}` with no value is left as written and reported as a warning (names only, never values). `SERVICE_*` tokens behave exactly as before.
- Anything else has no value and is reported as unresolved. A template with an unresolved token is marked `requires_configuration`, and the one-click route refuses it. Deploy it through the dashboard's Compose editor, or with `apps deploy-compose`, after filling the value in.

### Use a managed database

Some templates that ship their own PostgreSQL, MySQL or MariaDB container can use a [managed database](/managed-databases) instead. You then get its backups, point-in-time recovery, TLS settings and upgrades. This is a choice per install, and the bundled container stays the default.

- Dashboard: on the template page, turn on the database switch in the install form, or use **Deploy with managed database**.
- CLI: `levelrail-cli templates install <id> --managed-database [--database-name NAME]`. `templates get <id>` says whether a template supports it.
- API: `POST /api/v1/service-templates/{id}/install` with `"managed_database": true` and an optional `"database_name"`.

The install creates a new database, named after the app plus `db` unless you give a name, and refuses a name that is already taken. The app reads the host, port, user, password and name from the database when each container starts, so the password is never written into the compose file or the app settings. If the deploy fails, the new database is removed again. Deleting the app keeps the database.

Add `--protect` (or `"protect"` in the API) to schedule backups for it during the install. A redeploy of the app keeps the database link and does not bring the bundled container back.

## Save an app as a template

Custom templates turn an app you already run into a reusable one-click template. They are stored in the database, not in the binary.

<Steps>
<Step title="Save the app">

On the app's detail page, open the overflow menu and choose **Save as template**, or run:

```bash
levelrail-cli apps save-as-template my-app --description "staging-ready stack"
```

Levelrail derives a Compose body from the app's current desired state (one service, or every service of a multi-service app) and saves it with an ID of the form `custom-` plus 16 hex characters.

</Step>
<Step title="Find it">

In the dashboard it appears under **Your templates** in the same template grid. From the CLI, `levelrail-cli templates list --custom`.

</Step>
<Step title="Deploy or delete it">

A custom ID works anywhere a catalog ID does:

```bash
levelrail-cli templates deploy custom-a1b2c3d4e5f6a7b8 --name my-app-copy
levelrail-cli templates delete custom-a1b2c3d4e5f6a7b8
```

Deleting removes only the saved template. The source app and apps already deployed from it are untouched.

</Step>
</Steps>

A custom template never contains a secret value. Secret, database-derived, and Vault env entries carry only a key name or reference, and each one becomes a `${SERVICE_SECRET_<key>}` placeholder. `SECRET` is not a generated kind, so such a template always has `requires_configuration` set and must be deployed through the Compose editor, where you supply the real values.

The saved Compose body does not capture everything about the app:

- Domains stay with the source app. A new app starts with none, as with `apps clone`.
- Host port, bind address and bind mounts are specific to the source machine.
- Memory and CPU limits, the `/dev/shm` size and the health check are kept. Placement requests, swap, CPU pinning, disk and network limits are not.
- A health check keeps its path without the query string and without a custom `Host` header. A check whose command or path contains a secret is left out.

### Import from a GitHub repo

`levelrail-cli templates import --repo https://github.com/OWNER/REPO <id>` looks for `compose.yaml`, `compose.yml`, `docker-compose.yaml` or `docker-compose.yml` in the repo root and saves the first one found as a custom template. Add `/tree/REF/SUBPATH` to the address to search a sub folder on a branch or tag, or `/blob/REF/PATH` for one exact file. Only https github.com addresses are accepted. Env keys the file needs are listed after the import, and `--var NAME` names a `${NAME}` placeholder to fill at deploy time.

## Template sources

A template source is a Git repository of your own templates. Sources are off by default and need an admin (`root`).

<Steps>
<Step title="Turn sources on">

Open **Templates**, choose **Template sources**, then **Turn on**. This changes the runtime setting `templates.sources_enabled`.

</Step>
<Step title="Add and sync a repository">

Choose **Add source** and paste an HTTPS or SSH address on a public host. An SSH address also needs the name of an app whose stored deploy key it may use. Nothing is downloaded until you choose **Sync**.

</Step>
<Step title="Review and approve">

After a sync the page lists what is new, changed, removed or skipped. Open a template to read its `template.yaml` and `compose.yaml`, then approve it. An approval covers exactly the content you reviewed: when a later sync brings different content, the template needs a new review before it can be installed.

</Step>
</Steps>

Approved templates are named `source/template` and never replace a built-in one. Install one with `levelrail-cli templates install acme/blog`. The review shows the files exactly as they are and flags hard-coded values that look like secrets. Removing a source removes its templates and approvals; apps already installed from it keep running.

```bash
levelrail-cli templates sources add acme https://github.com/acme/templates.git
levelrail-cli templates sources sync acme
levelrail-cli templates sources approve acme/blog
levelrail-cli templates sources rm acme
```

## Static sites

An app whose `app.yaml` sets `build.type: static` has no container. The control plane copies the built output to a directory on its own host and Caddy serves it directly. These sites are created only by a git push to such an app. `levelrail-cli static-sites list` (and `GET /api/v1/static-sites`) lists their names and domains, and the Apps page shows a read-only **Static sites** card when any exist. See [app.yaml reference](/app-spec-reference#build) for the build types.

## API and CLI reference

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/service-templates` | `read` |
| `GET` | `/api/v1/service-templates/{id}` | `read` (also resolves a custom ID) |
| `POST` | `/api/v1/service-templates/{id}/deploy` | `deploy` (custom IDs only when no configuration is needed) |
| `POST` | `/api/v1/apps/{name}/compose` | `deploy` (plus `root` if the Compose body bind-mounts a host directory) |
| `POST` | `/api/v1/apps/{name}/save-as-template` | `write`, scoped to `{name}` |
| `GET` | `/api/v1/templates/custom` | `read` |
| `DELETE` | `/api/v1/templates/custom/{id}` | `write` |
| `GET`, `POST` | `/api/v1/templates/sources` | `root` |
| `DELETE` | `/api/v1/templates/sources/{name}` | `root` |
| `POST` | `/api/v1/templates/sources/{name}/sync` | `root` |
| `GET` | `/api/v1/templates/sources/{name}/templates` | `root` |
| `GET` | `/api/v1/templates/sources/{name}/templates/{id}` | `root` |
| `POST` | `/api/v1/templates/sources/{name}/templates/{id}/approve` | `root` |
| `GET` | `/api/v1/static-sites` | `read` |

```bash
levelrail-cli templates list [--custom]
levelrail-cli templates get <id>
levelrail-cli templates deploy <id> [--name NAME]
levelrail-cli templates delete <id>
levelrail-cli apps save-as-template <name> [--template-name NAME] [--description TEXT]
levelrail-cli static-sites list
```

`templates delete` only removes custom templates; the built-in catalog is read-only.

## Limits

- There is no versioning. A template's Compose body can change between control plane releases, and nothing records what an already-deployed app was created from.
- The built-in catalog is fixed per release. Templates from outside it come from a [template source](#template-sources) and need approval.

## Next steps

<CardGroup cols={2}>
<Card title="Template catalog" href="/template-catalog">

Every built-in template by category.

</Card>
<Card title="Starter kit templates" href="/templates">

Seven multi-service wiring patterns.

</Card>
<Card title="Deploying apps" href="/deploying-apps">

Roll out, roll back and operate what you deployed.

</Card>
<Card title="app.yaml reference" href="/app-spec-reference">

Build types and service settings.

</Card>
</CardGroup>
