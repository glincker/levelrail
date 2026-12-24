---
title: "Try a version before it goes live"
description: "Run a new version beside the live app on a private address, open it, then make it live or discard it."
"og:url": "https://docs.levelrail.com/try-before-live"
---

A normal deploy takes traffic as soon as its health check passes. A trial runs the new version in its own copy first, on an address only people who may open the app can sign in to. Visitors keep getting the live version until you make the new one live.

```bash
levelrail-cli apps candidate create web --wait                 # build the connected branch
levelrail-cli apps candidate create web --ref feature/checkout # or a branch, tag or commit
levelrail-cli apps candidate create web --image ghcr.io/acme/web:1.8
levelrail-cli apps candidate promote web                       # make exactly this version live
levelrail-cli apps candidate discard web                       # or remove it
```

In the dashboard, open the app's deploys and choose **Try a version**.

## What the copy shares with the app

- **Variables and databases:** the copy uses the app's own variables, so what you save in it is written to the real database. If the app takes a snapshot before each deploy, one is taken before the copy starts too.
- **Not shared:** volumes, published ports, deploy hooks, custom labels, scheduled jobs and worker processes. An app that keeps files in a volume starts without them.
- **Init containers and sidecars:** they stay out of the copy, because they get the app's variables and a migration in one of them would change the real database. If the new version cannot start without them, choose **Also run init containers and sidecars** in the dashboard, pass `--with-init-and-sidecars`, or send `"with_init_and_sidecars": true` to the API. A migration that the image runs in its own start command always runs.

## Make it live

Making a version live deploys the same image you tried through the normal deploy path: approvals, freezes, policies, signature checks and the health check all apply. It is refused when:

- the copy is not ready,
- the app's variables or settings changed since the trial started,
- another version went live in the meantime,
- the trial expired.

Discard the trial and start it again in those cases.

## Requirements and limits

- The platform primary domain is set, because the sign-in page is served from it, and an apps base domain or automatic hostnames are on.
- The app runs a container with an HTTP port and was deployed at least once. Static sites, Kubernetes apps and repositories that deploy several services together are not supported; for the last one you can name an image.
- An app in a protected environment, or one whose deploys wait for approval, cannot start a trial, because the copy would run unapproved code with its variables.
- If a freeze, protection or approval rule starts while the version is still building, the trial is refused. A freeze you already overrode for this trial does not stop it.
- One version per app can be on trial. It is removed after 4 hours by default, at most 7 days. Change this with the `deploy_candidate.*` [runtime settings](/runtime-settings-deploys#deploy_candidate).

The API is `GET`, `POST` and `DELETE /api/v1/apps/{name}/candidate` and `POST /api/v1/apps/{name}/candidate/promote`. Starting, promoting and discarding need the deploy ability.
