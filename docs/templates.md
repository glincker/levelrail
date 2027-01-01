---
title: "Starter kit templates"
description: "Seven starter-kit templates that show multi-service Compose wiring patterns: web plus database, worker plus queue, reverse proxy plus backends."
"og:url": "https://docs.levelrail.com/templates"
---

Starter kits are seven small multi-service templates in the [template catalog](/template-catalog). Unlike the rest of the catalog, where each entry deploys one open-source project, these show wiring patterns across two or three services: a web tier talking to a database, a worker pulling from a queue, a reverse proxy fanning out to backends. Use them to see how services, environment variables and start order fit together, then swap in your own images.

Swap the `web`, `api` or `worker` service's `image:` for your own build output. The environment variable names and the `depends_on:` graph are the part meant to be copied as is.

<img src="/assets/screenshots/templates-catalog-light.png" alt="Levelrail service templates page with category filters and the Starter Kits cards at the top" className="block dark:hidden" />
<img src="/assets/screenshots/templates-catalog.png" alt="Levelrail service templates page with category filters and the Starter Kits cards at the top" className="hidden dark:block" />

## Prerequisites

- A Levelrail server you can deploy to, with an account that can create apps.
- The `levelrail-cli` tool, if you deploy from the terminal (see [CLI reference](/cli-reference)).
- Your own image for each service you want to run in production. The templates run a minimal server built from each base image, so they work without any build step.

## The seven templates

| ID | What it demonstrates | Env vars |
| --- | --- | --- |
| `node-postgres-starter` | A Node web service depending on a healthchecked Postgres | `DATABASE_URL` (password generated via `$SERVICE_PASSWORD_DB`) |
| `redis-cache-starter` | A web service backed by a Redis cache (cache-aside) | `REDIS_URL` |
| `nextjs-postgres-starter` | The server-rendered-app-plus-database pairing behind most Next.js apps | `DATABASE_URL` (generated) |
| `static-site-api-starter` | A static frontend and a separate API service side by side | none required |
| `fastapi-postgres-starter` | A Python HTTP service wired to Postgres, the usual FastAPI backend pairing | `DATABASE_URL` (generated) |
| `worker-redis-queue-starter` | A background worker depending on a Redis queue, no HTTP port | `QUEUE_URL` |
| `nginx-multi-backend-starter` | One Nginx entrypoint routing to two independent backends | none required |

`$SERVICE_PASSWORD_*` tokens generate a real secret at deploy time, so no credential is stored in the template itself.

## Start ordering with depends_on

Every template with a real dependency declares `depends_on:` on it. The reconciler waits until the dependency's container is running before it creates the dependent service's container. This is Compose's `service_started` behavior: it orders startup but does not wait for the dependency to be healthy, and a `condition:` key is accepted with no additional effect. In `nginx-multi-backend-starter` the `proxy` service depends on both `orders` and `payments`.

<Note>
`depends_on:` orders startup only. If your service must wait until the database accepts connections, retry the connection in your code.
</Note>

## Deploy one

<Tabs>
<Tab title="Dashboard">

<Steps>
<Step title="Open Browse templates">

Go to **Apps**, choose **New app**, then **Browse templates**.

</Step>
<Step title="Pick a starter kit">

Search for "Starter Kits" and pick a template.

</Step>
<Step title="Review and deploy">

Review the pre-filled Compose body, then deploy.

</Step>
</Steps>

</Tab>
<Tab title="CLI">

```sh
levelrail-cli templates list
levelrail-cli templates get node-postgres-starter
levelrail-cli templates deploy node-postgres-starter --name my-app
```

</Tab>
</Tabs>

Once deployed, check the app's **Access details** card for the address and the generated credentials.

## First answer

After an install in the dashboard, the install form stays open and asks the app's login page every few seconds, or `/` when the template records none. When the app answers, it shows the path and how long it took since you pressed **Deploy**. A redirect, `401` or `403` counts as an answer, a gateway error does not. The check stops after five minutes and shows the reason. It returns no response body and no login value.

The same check is `GET /api/v1/apps/{name}/first-answer?since=<time>`, one attempt per call. In the terminal, `levelrail-cli templates deploy <id> --wait` polls it after the services are running and prints the first answer. `levelrail-cli templates install` reports whether each address is answering.

## Access details

An app deployed from a template records its template id and returns it as `template_id` on `GET /api/v1/apps/{name}`. Its app page then shows an **Access details** card on the overview, and the app header menu has **Open access details**, which opens the same content in a dialog. Apps without a recorded id show it too when they carry generated `SERVICE_PASSWORD_*`, `SERVICE_USER_*` or `SERVICE_FQDN_*` keys or are trials.

### How to sign in

For a template that records its login, the first card on the app page says how to get in: the page to open, whether you create the first account or use a login, which variable holds a generated password, and whether mail is connected. The same facts are in the terminal:

```bash
levelrail-cli templates login <app>
```

It prints the name of the variable that holds a generated password, never its value.

### Closed until setup is done

In some apps the first visitor becomes the administrator, and some start with a default login that their project publishes. When you install such a template, visitors must sign in to your Levelrail installation first, so nobody can take that account before you. Create your account or change the default login, then press **Setup is done, open the app**, or run `levelrail-cli templates login <app> --release`. AI agent tokens and sessions opened from a token link cannot open the app or skip this step.

This needs a primary domain. Without one the install continues and warns you that the app is open. You also get a warning when the app has no login of its own, or when the template does not record how the first person signs in: such an app is not closed. Turn the switch off in the install form, or pass `--no-hold`, to open the app right away. Published ports and other addresses that skip the sign-in are listed as warnings.

### Mail

If the template lists its mail variables, the install form has a **Send mail through** switch for your connected [email provider](/email-notifications). It fills in the variables the app reads and needs a root account. In the terminal:

```bash
levelrail-cli templates install <id> --mail-provider <provider-id> --mail-from app@example.com
```

### Credentials

The card shows the app address, the generated credentials, and the template's setup notes. Credential values stay masked until you press reveal. Reveal follows the app's environment policy: it is unavailable when reveal is disabled or secrets are write only, may ask for step-up confirmation, and a denied reveal shows an error. The same flow is the app's environment page, or `levelrail-cli apps env get <app> <KEY> --reveal` with the `secrets:reveal` ability. The browse templates dialog shows the same result after a deploy.

<Tip>
Use `levelrail-cli apps env get <app> <KEY> --reveal` in scripts that need a generated value, and keep it out of shell history and logs.
</Tip>

### From the terminal

`levelrail-cli templates login <app>` prints the address, health, setup notes and the names of the likely login values of an app installed from a template. It prints no values.

Likely login values, chosen by name. They may have been changed since install. Database root, mail and signing secrets are left out; see all variables with `apps env list <app>`.

```bash
levelrail-cli templates login my-app
levelrail-cli templates login my-app --reveal
```

`--reveal` asks for your password once and shows only those login values, not every secret of the app. It follows the same rules as `apps env get --reveal`: it needs a terminal and the `secrets:reveal` ability, respects the reveal policy and write-only secrets, and every value read is audited. If your account uses two-factor authentication, the server accepts each authenticator code once, so one value is shown per run. Pick another with `--key <NAME>`.

Some apps create the first account in the browser instead; follow the setup notes.

## Caveats

Each template's Compose body is checked structurally in the test suite (parse, validation, expansion into services, dependency cycles, health check presence). Templates are reference wiring, not production-ready apps: the `web`, `api` and `worker` services run a minimal server built from their base image's own runtime (Node's `http` module, Python's `http.server`) so that nothing needs installing at start. Replace them with your own image.

<Warning>
The minimal servers are placeholders. Do not expose a template's default service to users without replacing its image.
</Warning>

## Shipping a config file with a template

Apps that need a config file at start declare it as a top-level Compose `configs:` entry with inline `content:` and reference it from the service with a `target:` path. The file is written into the container before it starts. `file:` and `external:` sources are not supported. See [App files](/app-files) for limits and editing after install.

## Next steps

- [Template catalog](/template-catalog): every template, not only the starter kits.
- [Templates and registry](/templates-and-registry): how deploys and `$SERVICE_...` variables work.
- [Compose apps](/compose-apps): running your own multi-service Compose file.
- [App files](/app-files): config files, limits and editing after install.
- [CLI reference](/cli-reference): every `templates` and `apps env` command.
