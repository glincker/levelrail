---
title: "Pull request preview defaults and safety"
sidebarTitle: "Preview defaults and safety"
description: "What a pull request preview gets by default: domain and DNS record, data and secret defaults, password protection, TTL, cap and idle sleep."
"og:url": "https://docs.levelrail.com/previews"
---

Open a pull request and Levelrail builds its head commit, deploys it as `<app>-pr-<n>` on its own domain, and posts one comment on the pull request with the URL. Push again and the same preview updates. Close or merge the pull request and everything the preview created is removed, including its DNS record.

This page covers the lifecycle and the safety defaults. Related pages:

- [Preview environments](/preview-environments): setup, limits, branch deploys and pull request comment commands.
- [Deploy thumbnails](/deploy-previews): the small picture of an app saved after a deploy, not a running preview.
- [Git integrations](/git-integrations): the git hosts that support previews and the status reporting each one gets.

## Turn it on

Connect a git source to the app, then enable previews on the app's Previews page (or `levelrail-cli apps previews enable <app>`). Turn on `pr-status` if you want the pull request comment and commit status. Previews are off until you do both.

## What a preview gets

| Property | Default |
| --- | --- |
| Name | `<app>-pr-<n>` |
| Domain | `<app>-pr-<n>.<apps base domain>` when an apps base domain is set, otherwise `pr-<n>.<app>.<primary domain>`, otherwise host and port only |
| DNS | A record is created when automatic DNS is on, and removed on teardown. A wildcard record for the base domain already covers the one-label host, so nothing is written then |
| Resources | `256Mi` memory and `0.25` CPU, never more than the app itself has |
| Idle | Sleeps after 30 idle minutes and wakes on the next request |
| Access | Password protected: user `preview` and a generated password, on preview domains |
| Search engines | Hidden: `X-Robots-Tag` and a deny-all `robots.txt` |
| Database | None: no database credentials reach the preview |
| Fork pull requests | Wait for approval and get no environment variables |

Platform defaults come from `APP_PREVIEW_MEMORY`, `APP_PREVIEW_CPU` and `APP_PREVIEW_IDLE_SLEEP_MINUTES` (0 turns idle sleep off). Every one of them can be overridden per app. A deploy context can set `replicas`, `memory` and `cpu`; memory and cpu stay capped by these limits, and replicas by `APP_PREVIEW_MAX_REPLICAS` (default 3).

## Environment variables per preview

A preview inherits the app's plain environment, minus database connection variables (see below). Use [preview-only overrides and branch overrides](/environments) to give a preview its own values: they are applied last, so they always win.

## Previews for several apps from one repository

When several apps are connected to the same repository, a pull request creates a preview only for the apps it touches. An app with watch paths (deploy paths, or `build.watchPaths` in `app.yaml`) is skipped when none of the changed files match. An app with no paths, or a pull request whose files cannot be listed, is previewed as before. An app that already has a preview keeps being updated.

The previews of one repository and pull request form a group. Each one gets `PREVIEW_URL_<APP>` for every other app in the group, for example `PREVIEW_URL_API` for the app `api`. A sibling that is not deployed yet gets the host it will be assigned, so the address can be wrong if that host is taken before it deploys. Static site previews do not receive these variables, and neither do hosts when no preview domain is configured.

```sh
levelrail-cli apps previews groups list
levelrail-cli apps previews groups teardown github.com/acme/shop 42
```

The API is `GET /api/v1/preview-groups` and `POST /api/v1/preview-groups/teardown` with `{"repo": "...", "pr_number": 42}`. Teardown needs deploy access to every app in the group.

## Database strategy

| Strategy | What the preview talks to |
| --- | --- |
| `none` (default) | Nothing. Variables that look like database connections (`DATABASE_URL`, `*_DB_*`, `REDIS_URL`, `POSTGRES_*` and similar) and the app's attachment variable are dropped |
| `fresh` | An empty database of the same engine and version as the app's attached database, created for the preview and deleted with it |
| `seed` | A new database restored from the latest succeeded backup of the named seed database, in the background. Without a backup or a restore runner the preview keeps an empty database and says so |
| `shared` | The production database. Opt in only for read-mostly apps you trust: every preview can read and change production data |

Databases declared in `app.yaml` with `ephemeralInPreviews` or `isolatedInPreviews` keep working as before and take precedence for multi-service previews. Add `seedFrom: latest` to an ephemeral database to start it from the latest succeeded backup of the database with the same key instead of empty; the default `none` starts empty, and a missing backup, a different engine or low free disk falls back to empty with the reason shown on the preview.

The name matching for `none` is a heuristic. If a credential has an unusual name, set it to an empty value with a preview-only override.

## Lifecycle

- Each app keeps at most the platform cap of live previews (`APP_PREVIEW_ENV_MAX_PER_APP`), or its own number under Previews. At the cap the oldest preview is evicted, or the new pull request is skipped, depending on the app's policy.
- A preview with no new pushes for the TTL (default 7 days, `APP_PREVIEW_TTL`, per app in hours) is removed even if the close event never arrived. **Extend** adds time to one preview from the Previews page or `levelrail-cli previews extend <app> <pr> --hours 48`.
- Teardown removes the preview's services, its databases, and the DNS record Levelrail created. If any step fails the row stays, marked failed with the reason, and the next teardown or sweep retries only what is left. Images and volumes are reclaimed by the normal image and orphaned volume cleanup, since the preview app no longer exists.
- Each preview has a status (`deploying`, `active`, `failed`, `awaiting_approval`, `limit_reached`) and a reason, shown in the list and the pull request comment.

## Feedback on the pull request

One comment per pull request is created and then edited in place: building, ready (with the URL, the commit, a link to the build logs and when the preview is cleaned up), failed (with the reason), removed. A failing build also marks the commit status failed.

## Forks

A pull request from a fork never deploys on its own, and never receives the app's environment variables, secrets or overrides. Three controls, in order of risk:

1. Default: the pull request waits. A maintainer reviews it and approves a one-time deploy from the Previews page or `levelrail-cli apps previews approve <app> <pr> --sha <commit> --yes`. The approval covers only that commit, so a newer push refuses it. The preview runs without the app's environment.
2. `--share-secrets` on approve (or the checkbox in the dialog) gives that one deploy the app's environment, secrets and overrides.
3. `allow-forks` deploys fork pull requests without approval, still without environment. `fork-secrets` is what lets them have it: leave it off unless every contributor is trusted.

A new push from the fork needs a new approval.

## Password protection

Previews and branch deploys are password protected by default. The username is `preview` and Levelrail generates the password for each app. It is stored encrypted with the app's other secrets and applied to each preview domain when it deploys, so the control plane needs its master key. If the password cannot be applied, the preview is not published and is marked failed with the reason. Static site previews work the same way.

An app whose preview policy was already saved keeps the setting stored there, on or off. See [Upgrade to 2.0](/upgrade-to-2-0#previews-are-password-protected) if you are upgrading.

### Reveal the password

- **Dashboard:** open the app's Previews page and select **Reveal** next to **Preview password**. You are asked to confirm your password. The row appears once the app has a preview password.
- **CLI:** `levelrail-cli apps preview-policy reveal-gate-password <app>` prints the username and password after asking for your password.

Revealing needs the read sensitive ability and is recorded in the audit log. An API token needs the `secrets:reveal` ability, an owning user and that user's password. A control plane with `APP_SECRET_REVEAL=disabled`, or an app with write-only secrets, does not allow reveal.

Only a generated password can be revealed. A password you set yourself cannot be read back. **Rotate** (or `levelrail-cli apps preview-policy rotate-gate-password <app>`) generates a new one and applies it to running protected previews.

### Set your own password, or turn protection off

```sh
levelrail-cli apps previews settings web --gate-username reviewer --gate-password "$PREVIEW_GATE_PASSWORD"
levelrail-cli apps previews settings web --gate=false
```

In the dashboard, use **Require basic auth on previews** in the preview policy card on the app's Previews page. Turning it off removes the password from running previews at once. A password you set by hand on a preview's domain is kept.

## CLI

```
levelrail-cli previews list [app] [flags]
levelrail-cli previews extend <app> <pr> [--hours 24] [flags]
levelrail-cli previews delete <app> <pr> [flags]
levelrail-cli previews redeploy <app> <pr> [--sha S] [--wait] [flags]
levelrail-cli previews stop <app> <pr> [flags]
levelrail-cli previews wake <app> <pr> [flags]
levelrail-cli previews settings <app> [flags]
levelrail-cli previews approve <app> <pr> --sha <commit> --yes [--share-secrets]
```

`previews` is the same command as `apps previews`. `settings` shows the policy, or changes it when you give flags: `--max-previews`, `--ttl-hours`, `--memory`, `--cpu`, `--idle-sleep-minutes`, `--database none|shared|fresh|seed`, `--seed-database`, `--allow-forks`, `--fork-secrets`, `--gate` (on by default, `--gate=false` turns it off), `--gate-username`, `--gate-password`, `--allow-indexing`.

### Previews from an image your CI built

`levelrail-cli apps previews create <app> --pr N --image REF [--branch B] [--sha S]` deploys an image as the preview for one pull request, with no source fetch or build on the server. It calls `POST /api/v1/apps/{name}/previews` with `pr_number`, `image`, `branch` and `sha`, and needs the deploy ability. `apps previews ls` and `apps previews rm <app> <pr>` are aliases of `list` and `teardown`.

```
levelrail-cli apps previews create web --pr 42 --image ghcr.io/acme/web:pr-42
```

The app needs a connected source repository with previews enabled. Image previews never evict another preview, so at the app's preview limit the request gets 409 and you remove one first. Apps with databases or more than one service are refused with 409, as are protected environments. The GitHub Action does this for you with the `preview`, `pr-number` and `preview-teardown` inputs, see `integrations/github-action/README.md`.

## API

| Route | Does |
| --- | --- |
| `GET /api/v1/apps/{name}/previews` | List an app's previews |
| `POST /api/v1/apps/{name}/previews/{number}/extend` | Add hours to one preview's expiry |
| `POST /api/v1/apps/{name}/previews/{number}/teardown` | Remove one preview now |
| `POST /api/v1/apps/{name}/previews/{number}/redeploy` | Rebuild one preview at its recorded head commit or image (optional `sha` must match; a held fork preview answers 409) |
| `POST /api/v1/apps/{name}/previews/{number}/stop` | Stop one preview without removing it; its expiry keeps running |
| `POST /api/v1/apps/{name}/previews/{number}/wake` | Start a stopped preview again |
| `POST /api/v1/apps/{name}/previews/{number}/approve` | Deploy a held fork pull request once (`head_sha` required, 409 when the pull request moved on; `share_secrets` optional) |
| `GET`, `PUT /api/v1/apps/{name}/preview-policy` | Read or change the policy |

## What this does not do

Preview databases are not migrated or reset between pushes, a `seed` restore is not waited on before the app starts, and previews run on the same node as the control plane's other workloads unless the app is placed elsewhere.
