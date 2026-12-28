---
title: "Release groups"
description: Ship several apps together, from images or git refs, with one approval, health gates and restore on failure.
"og:url": "https://docs.levelrail.com/release-groups"
---

A release group is an ordered list of apps that ship together. A run builds what needs building, waits for approval where an environment is protected, then deploys the apps in order. If one does not become healthy, the apps already changed go back to what they ran before.

## Set up a group

```
levelrail-cli release-groups set shop --apps api,worker,web --health-timeout 300
```

In the dashboard, open **Releases** and choose **New group**. You need the deploy ability on every app in the group.

## Run a release

```
levelrail-cli release-groups run shop --ref api=v1.4 --ref web=main --image worker=ghcr.io/x/worker:14 --wait
```

Each app takes an image or a git ref. Apps you leave out are not touched. A git ref needs the app to have a git source.

1. **Building.** Every ref is built, one at a time. If one build fails, nothing is rolled out. A failed build stays in that app's deploy history with its log.
2. **Waiting for approval.** Only when an app is in a protected environment. Each protected app gets one request on the **Deploy approvals** page; all requests of a run share the run id as their batch, so one batch approval covers them. The run page shows the commit range and migration warnings. Whoever started the run cannot approve it.
3. **Rolling out.** Apps deploy in group order and each must turn healthy. Freezes, app locks and running deploys are checked again before each step.

Rejecting a request cancels the run. An expired request expires the run; the built images stay. Editing an app after approval was requested voids it: cancel the run and start a new one.

```
levelrail-cli release-groups cancel shop --run RUN_ID
levelrail-cli release-groups history shop
levelrail-cli release-groups rollback shop --run RUN_ID
```

Cancel works while a run is building or waiting. After that, roll back.

## What a restore does not undo

Database migrations are not undone when an app is put back. Read the warnings before approving. Rolling back a finished run by hand is refused for apps in a protected environment; roll those back one at a time.

## After a restart

A run that was building or rolling out is marked failed and is not retried. A run waiting for approval keeps waiting.

## API

| Method and path | Does |
| --- | --- |
| `PUT /api/v1/release-groups/{name}` | Create or replace a group |
| `POST /api/v1/release-groups/{name}/runs` | Start a run with `images` and `refs` |
| `GET /api/v1/release-groups/{name}/runs/{id}` | Read one run |
| `POST /api/v1/release-groups/{name}/runs/{id}/cancel` | Stop a building or waiting run |
| `POST /api/v1/release-groups/{name}/runs/{id}/rollback` | Restore a finished run |
