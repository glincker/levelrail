---
title: "Integrations"
description: Connect Sentry, GlitchTip, PostHog or Grafana so every deploy is recorded there, or attach other third-party tools to inject their env vars at deploy time.
"og:url": "https://docs.levelrail.com/integrations"
---

An integration is a third-party tool you can attach to an app from a small curated catalog. When you attach one, Levelrail stores the values it needs (an API key, a DSN) with the same envelope encryption every app secret uses. It then injects the tool's env vars into the app's container at the next build or deploy.

Sentry, GlitchTip, PostHog and Grafana can also be [connected](#connected-error-tracking-and-analytics): Levelrail then creates the project, sets the keys and records each deploy for you. Every other tool in the catalog injects the env vars you paste.

## Connected error tracking and analytics

Connect a server once, then attach any app to it.

Levelrail also has its own [error tracking](/error-tracking) that needs no other server. It uses the same `SENTRY_DSN` variable, so pick one of the two for an app.

| Service | Sets on the app | Records each deploy as | Counts new errors | API key needs |
| --- | --- | --- | --- | --- |
| GlitchTip | `SENTRY_DSN` | Release and deploy | Yes | `org:read`, `project:read`, `project:write`, `project:releases`, `event:read` |
| Sentry (beta) | `SENTRY_DSN` | Release and deploy | Yes | the same scopes as GlitchTip |
| PostHog (beta) | `NEXT_PUBLIC_POSTHOG_KEY`, `NEXT_PUBLIC_POSTHOG_HOST` | Annotation | No | `project:read`, `project:write`, `annotation:write` |
| Grafana | Nothing | Organization annotation, tagged `deploy`, `app:<name>` and `environment:<name>` | No | `annotations:read`, `annotations:create` |

### Connect a server

An instance admin does this once per server.

<Tabs>
<Tab title="Dashboard">

Open **Integrations**, find **Error tracking and analytics** and choose **Connect a server**. A GlitchTip or Grafana app that already runs here with a domain is suggested with its address filled in. Turn on **Let app owners use it** when people who are not instance admins should attach their own apps.

</Tab>
<Tab title="CLI">

```sh
levelrail-cli apps tracking connect glitchtip --url https://errors.example.com --key-stdin < key.txt
levelrail-cli apps tracking connections
levelrail-cli apps tracking recheck glitchtip
levelrail-cli apps tracking disconnect glitchtip
```

The key can also come from `APP_TRACKING_API_KEY`. Add `--shared` to let app owners use the connection.

</Tab>
</Tabs>

The key is checked before it is saved, stored encrypted and never shown again. It is sent only to the address you saved, and redirects are not followed. Private and loopback addresses and plain http are refused until you turn on the runtime setting `tracking.allow_private_networks`. Plain http then works for those addresses only, never for a public one. A connection that an app still uses cannot be disconnected.

### Attach an app

On the app's **Integrations** tab choose **Attach**, or use the CLI:

```sh
levelrail-cli apps tracking attach my-app glitchtip
levelrail-cli apps tracking attach my-app glitchtip --project existing-project
levelrail-cli apps tracking test my-app
levelrail-cli apps tracking status my-app
levelrail-cli apps tracking detach my-app
```

Without `--project` a new project named after the app is created. If attaching fails halfway, or you detach and attach again, that project is used again. A second project for the same app has to wait for `tracking.create_cooldown`, 30 seconds by default. Only an instance admin can pick an existing project, because it may belong to another team. The app needs its framework's Sentry or PostHog SDK installed; the variables reach it at the next deploy.

### After each deploy

Finished deploys are reported about once a minute, with their commit id and environment. Commit messages and author names are not sent. While the server is down its deploys wait and are reported once it answers. A deploy the server refuses is tried again with growing pauses, up to `tracking.max_attempts` times. The first deploy after attaching also sends one test event and shows whether it arrived.

For Sentry and GlitchTip the deploy page shows how many errors were first seen while that deploy was the newest one, with a link to them. Counting stops after `tracking.error_window`, 24 hours by default. See the [runtime settings](/runtime-settings-observability#tracking) for the interval and time limits.

Detaching removes the variables at the next deploy. The project and its data stay on the server. Source maps are not uploaded; use the vendor's build plugin for that.

## Attaching an integration

<Tabs>
<Tab title="Dashboard">

Open an app, go to its **Integrations** tab, and use **Attach integration** under **Third-party tools**. Search the catalog, pick a tool, fill in its required fields, and save. The values you type are never shown again after saving.

</Tab>
<Tab title="CLI">

```sh
levelrail-cli apps integrations catalog
levelrail-cli apps integrations add my-app sentry --field SENTRY_DSN=https://key@o0.ingest.sentry.io/0
levelrail-cli apps integrations list my-app
levelrail-cli apps integrations remove my-app <attachment-id>
```

Optional fields that you leave out take the default listed in the catalog below.

</Tab>
</Tabs>

## Precedence

Integration env vars are injected as a default, the same tier as a project, organization or environment shared env var. If the app's own `app.yaml` or dashboard env already declares the same variable name, the app's own value wins. Detaching an integration removes its env vars at the app's next deploy.

## Catalog

| Tool | What it does | Env var(s) | Setup |
| --- | --- | --- | --- |
| [Sentry](https://docs.sentry.io/platforms/node/configuration/options/) | Error tracking and performance monitoring. | `SENTRY_DSN` | Paste the DSN from your Sentry project's client keys settings. |
| [PostHog](https://posthog.com/docs/libraries/next-js) | Product analytics, feature flags, and session replay. | `NEXT_PUBLIC_POSTHOG_KEY`, `NEXT_PUBLIC_POSTHOG_HOST` (optional, defaults to `https://us.i.posthog.com`) | Paste your project API key from PostHog's project settings. |
| [GlitchTip](https://glitchtip.com/sdkdocs/node) | Self-hosted, Sentry-SDK-compatible error tracking. | `SENTRY_DSN` | Paste the DSN from your GlitchTip project. |
| [OneUptime](https://oneuptime.com/docs/en/telemetry/open-telemetry) | Error tracking, uptime, logs and APM over OpenTelemetry. | `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_ENDPOINT` (optional, defaults to `https://oneuptime.com/otlp`), `OTEL_SERVICE_NAME` (optional) | Paste the header carrying your service token, for example `x-oneuptime-token=<token>`. |
| [Plausible](https://plausible.io/docs/nextjs-integration) | Privacy-first web analytics. | `NEXT_PUBLIC_PLAUSIBLE_DOMAIN`, `NEXT_PUBLIC_PLAUSIBLE_API_HOST` (optional, defaults to `https://plausible.io`) | Enter the site domain registered in Plausible. |
| [Datadog](https://docs.datadoghq.com/tracing/trace_collection/library_config/nodejs/) | APM tracing, infrastructure, and log monitoring. | `DD_API_KEY`, `DD_SITE` (optional, defaults to `datadoghq.com`) | Paste an API key from Datadog's organization settings. |
| [Axiom](https://axiom.co/docs/send-data/nextjs) | Log and event data platform. | `AXIOM_TOKEN`, `AXIOM_DATASET` | Create an API token and dataset in Axiom, then paste both. |
| [Better Stack](https://betterstack.com/docs/logs/javascript/install/) | Log management and uptime monitoring. | `LOGTAIL_SOURCE_TOKEN` | Paste the source token from your Better Stack log source. |
| [LogSnag](https://docs.logsnag.com/quick-start) | Real-time event notifications and analytics. | `LOGSNAG_TOKEN`, `LOGSNAG_PROJECT` | Paste an API token and your project name from LogSnag's settings. |
| [BugSnag](https://docs.bugsnag.com/platforms/javascript/) | Error monitoring and stability management. | `BUGSNAG_API_KEY` | Paste the API key from your BugSnag project's settings. |
| [New Relic](https://docs.newrelic.com/docs/apm/agents/nodejs-agent/installation-configuration/install-nodejs-agent/) | Full-stack observability and APM. | `NEW_RELIC_LICENSE_KEY` | Paste your account's license key from New Relic's API keys page. |
| [OpenAI](https://platform.openai.com/docs/quickstart) | Language, image and audio models. | `OPENAI_API_KEY`, `OPENAI_BASE_URL` (optional) | Paste an API key from the OpenAI platform. |
| [Anthropic](https://docs.anthropic.com/en/api/client-sdks) | Claude language models. | `ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` (optional) | Paste an API key from the Claude Console. |
| [OpenRouter](https://openrouter.ai/docs/quickstart) | One key for models from many vendors. | `OPENROUTER_API_KEY` | Paste an API key from OpenRouter. |
| [Stripe](https://docs.stripe.com/keys) | Payments and subscriptions. | `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET` (optional) | Paste a secret or restricted key, and the signing secret of your webhook. |
| [Resend](https://resend.com/docs/send-with-nodejs) | Transactional email. | `RESEND_API_KEY` | Paste an API key from Resend. |
| [Clerk](https://clerk.com/docs/guides/development/clerk-environment-variables) | Sign-in and user profiles. | `NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY`, `CLERK_SECRET_KEY` | Paste both keys from Clerk's API keys page. |
| [Upstash Redis](https://upstash.com/docs/redis/sdks/ts/getstarted) | Serverless Redis over HTTP. | `UPSTASH_REDIS_REST_URL`, `UPSTASH_REDIS_REST_TOKEN` | Paste both values from the database's REST section. |
| [Cloudinary](https://cloudinary.com/documentation/node_integration) | Image and video delivery. | `CLOUDINARY_URL` | Paste the API environment variable from Cloudinary. |
| [Langfuse](https://langfuse.com/docs/observability/sdk/overview) | Tracing for language model apps. | `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY`, `LANGFUSE_BASE_URL` (optional, defaults to `https://cloud.langfuse.com`) | Paste both keys from the project settings. |
| [Unleash](https://docs.getunleash.io/sdks/next-js) | Feature flags. | `UNLEASH_SERVER_API_URL`, `UNLEASH_SERVER_API_TOKEN` | Enter your server's `/api` address and a backend token. |

Every entry links to the vendor's own setup docs. Self-hosted Sentry, PostHog and Plausible work too: point the DSN or host field at your own instance.
