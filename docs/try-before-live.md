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
levelrail-cli apps candidate create shop --service api         # one service of a shared repository
levelrail-cli apps candidate promote web                       # make exactly this version live
levelrail-cli apps candidate discard web                       # or remove it
```

In the dashboard, open the app's deploys and choose **Try a version**. For a static site, use the **Deployments** tab of its page.

## One service of a shared repository

When one repository deploys several services, each service has its own trial. Pick the service in the dashboard, or pass `--service`. Only that service is built and only it goes live; the others keep running as they are. `levelrail-cli apps candidate list shop` shows which services you can pick.

The copy talks to the live versions of the other services. The repository belongs to one of the apps, so you need deploy access to that app too, and both must be in the same project and environment. A service that runs a ready made image can be tried with another image.

## Static sites

A trial builds the site from its connected repository, with the site's own build settings, into a directory of its own. The live files are not touched. Making it live publishes exactly the files you tried and adds a deploy you can roll back.

- The private address asks for a sign-in like any other trial. Its pages are never stored in shared caches.
- The copy serves files only: forms and rules that forward a path to another app do not work in it.
- A site without a connected repository, such as an uploaded folder, has nothing to build a trial from.

## What the copy shares with the app

- **Variables and databases:** the copy uses the app's own variables, so what you save in it is written to the real database. If the app takes a snapshot before each deploy, one is taken before the copy starts too.
- **Not shared:** volumes, published ports, deploy hooks, custom labels, scheduled jobs and worker processes. An app that keeps files in a volume starts without them.
- **Init containers and sidecars:** they stay out of the copy, because they get the app's variables and a migration in one of them would change the real database. If the new version cannot start without them, choose **Also run init containers and sidecars** in the dashboard, pass `--with-init-and-sidecars`, or send `"with_init_and_sidecars": true` to the API. A migration that the image runs in its own start command always runs.

## Make it live

Making a version live deploys the same version you tried through the normal deploy path: approvals, freezes, policies, signature checks and the health check all apply. If the app requires signed commits, the commit is checked again. It is refused when:

- the copy is not ready,
- the app's variables or settings changed since the trial started,
- another version went live in the meantime,
- the trial expired,
- it is a static site whose environment became protected or needs approval since the trial started.

Discard the trial and start it again in those cases.

## Requirements and limits

- The platform primary domain is set, because the sign-in page is served from it, and an apps base domain or automatic hostnames are on.
- The app was deployed at least once, and is a static site or a container with an HTTP port. Kubernetes apps are not supported.
- An app in a protected environment, or one whose deploys wait for approval, cannot start a trial, because the copy would run unapproved code with its variables.
- If a freeze, protection or approval rule starts while the version is still building, the trial is refused. A freeze you already overrode for this trial does not stop it.
- One version per app can be on trial. It is removed after 4 hours by default, at most 7 days. Change this with the `deploy_candidate.*` [runtime settings](/runtime-settings-deploys#deploy_candidate).

The API is `GET`, `POST` and `DELETE /api/v1/apps/{name}/candidate` and `POST /api/v1/apps/{name}/candidate/promote`. Starting, promoting and discarding need the deploy ability.
