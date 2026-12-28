---
title: "Error tracking"
description: Point any Sentry SDK at your control plane, group errors into issues, and see which deploy produced them.
"og:url": "https://docs.levelrail.com/error-tracking"
---

Apps report errors to the control plane with the Sentry SDK they already use. Events are grouped into issues, each tied to the deploy that was current when it arrived, and shown on the app's **Observe, Errors** page. Nothing leaves the node, and nothing is stored until you turn error tracking on for an app.

## Turn it on

In the dashboard, open the app, then **Observe, Errors**, and choose **Turn on error tracking**. Or:

```bash
levelrail-cli apps error-tracking enable web
```

You get a DSN. It is shown once, and enabling again rotates it (the old DSN gets 401s):

```
SENTRY_DSN=https://<key>@cp.example.com/api/v1/sentry/1
```

Set it on the app and redeploy. The project number in the DSN is always `1`; the key alone identifies the app.

## SDK setup

JavaScript:

```js
import * as Sentry from '@sentry/node'
Sentry.init({ dsn: process.env.SENTRY_DSN, release: process.env.GIT_SHA })
```

Python:

```python
import os, sentry_sdk
sentry_sdk.init(dsn=os.environ["SENTRY_DSN"], release=os.environ.get("GIT_SHA"))
```

Go:

```go
sentry.Init(sentry.ClientOptions{Dsn: os.Getenv("SENTRY_DSN"), Release: os.Getenv("GIT_SHA")})
defer sentry.Flush(2 * time.Second)
```

Any other Sentry SDK works the same way. Browser SDKs are supported (the receiver answers CORS preflights).

## Source maps for browser errors

A minified browser stack names files like `app.4f2a.js` and columns in the thousands. Upload the build's source maps and the issue detail shows the original file, line, column and function instead.

1. Give the SDK a `release` that changes with each build, and generate source maps in your bundler.
2. Upload the maps from the build output, under the same release:

```bash
levelrail-cli apps errors sourcemaps upload web ./dist --release "$GIT_SHA"
levelrail-cli apps errors sourcemaps list web
levelrail-cli apps errors sourcemaps delete web --release "$GIT_SHA"
```

A directory uploads every `*.map` under it (CSS maps are skipped). `app.4f2a.js.map` is stored as the map of `app.4f2a.js`. A frame matches when the event's release is the same and the file name of the frame URL is the same, whatever its path or query string. Two maps with the same file name in one upload are refused.

Frames are resolved when you read an issue (dashboard, `apps errors get`, or the API), so maps uploaded after an error arrived still apply. Ingest and grouping are unchanged: issues are grouped by the frames the SDK sent. A mapped frame is marked **source map** and keeps its minified position. The function name comes from the map's names at the calling position, so it can be missing or approximate. When minified frames have no map, the issue shows the upload command to run.

- `sourcesContent` is removed before a map is sent and again before it is stored. Your source code is not kept.
- Index maps (with `sections`) are not supported.
- Uploading and deleting need the same permission as resolving an issue; listing needs read access.
- Maps are removed when the app is deleted for good (after the undo window, when there is one).
- One request decodes at most four times the maximum map size; frames past that stay as received.

These limits are [runtime settings](./runtime-settings.md) and apply without a restart. The variable only sets the default:

| Setting | Default | Variable |
| --- | --- | --- |
| `errors.sourcemap_max_bytes`, largest map | 20 MiB | `APP_ERROR_SOURCEMAP_MAX_BYTES` |
| `errors.sourcemap_releases`, releases kept per app (oldest upload goes first) | 10 | `APP_ERROR_SOURCEMAP_RELEASES` |
| `errors.sourcemap_app_max_bytes`, space per app (oldest releases go first) | 256 MiB | `APP_ERROR_SOURCEMAP_APP_MAX_BYTES` |
| `errors.sourcemap_files`, maps per release | 500 | `APP_ERROR_SOURCEMAP_FILES` |

## How errors are grouped

An event joins an issue by fingerprint, in this order:

1. The SDK's own `fingerprint`, when it is more than `["{{ default }}"]`.
2. The exception type plus the innermost in-app stack frame (module or file, and function; line numbers are ignored so a code edit does not split an issue).
3. The message with digits, hex ids and UUIDs collapsed, for events with no exception.

An issue is `open`, `resolved` or `ignored`. A resolved issue that receives a new event reopens and is flagged as a regression. Each issue records the SDK `release` and the deploy that was newest when its last event arrived.

## Resolve or ignore many at once

After a fix, tick the errors on the **Errors** page (or **Select all shown**, which covers only the listed ones) and choose **Resolve**, **Ignore** or **Reopen**. Changing a filter or the search clears the ticks. Keep the page open until the run ends.

The result offers **Undo**, which puts back the status each error had. An error that changed in the meantime, for example one that came back, is left as it is. A resolved error opens again when it happens again. An ignored one stays hidden until you reopen it.

## Errors of all apps

The **Errors** page (`/errors`, also in the command palette) lists the errors of the apps you may read, with shared causes first. It is for people with instance access or a role in the default team. Members of only other teams are refused and use each app's **Errors** page. Filters for status, time, new or returned errors, project, app and title text are kept in the address.

```bash
levelrail-cli errors list --since 24h --new
levelrail-cli errors causes --project shop
levelrail-cli errors resolve --cause <id> --dry-run
levelrail-cli errors resolve --cause <id> --yes
```

Errors are grouped only by these rules, applied in order. Everything else stays ungrouped.

1. Errors that name the same managed database or app and first appeared close together.
2. Errors of one app that first appeared right after one of its deploys went live. No rollback is offered when the release before failed its post-deploy watch or the app was already rolled back automatically.
3. The same error in several apps built from one repository.

A cause only names databases and apps you may read. Its id covers the errors in it, so if the group changes, `--cause` with the old id changes nothing and you list again.

Before anything changes you see each error with its current status. An error whose status changed in the meantime is left as it is. After a change, **Undo** puts the earlier statuses back, under the same checks. Undo does not restore the "returned" mark of an error. Agent tokens cannot read the page's data without production access and cannot change errors through it.

Errors from before an app was created are left out, so a new app does not show those of an older one with the same name. A service removed from a compose app and added again keeps its earlier errors.

Apps that have error tracking turned off send nothing and do not appear here. Turn it on per app.

The time window, list size, grouping windows and the most errors one change may cover are runtime settings named `errors.fleet_*` and `errors.cause_*`. Grouped causes are reused for a short time, longer for the inbox, so a new error can take that long to join a cause. A search or a chosen time window is grouped fresh every time.

## Find the deploy that likely caused an error

An open issue has a **Likely cause** section. It shows the deploy that was live when the error first appeared and the commits that deploy brought in. Commits that change a file in the stack trace come first and are marked **Likely**. It is a comparison by time and file name, not proof, so read the commit before you act on it.

- When the first event is still stored and its `release` names a deploy (a commit SHA, `name@sha`, an image tag or a deploy id), that deploy is used instead of the time. An old browser tab reports the build it loaded.
- **Roll back** appears while that deploy is still live, for people who may deploy. It returns to the deploy before it.
- **Copy as issue** copies Markdown with the title, the deploy, the commits and the stack trace. Request data is left out.
- Commits need a connected GitHub, GitLab or Gitea repository. Without one the deploy is still shown, with a note that says what is missing. File matching also needs a connection that can read the repository.
- Viewing it needs read access to the app. Known secret values are masked in commit text.

```bash
levelrail-cli apps errors why web <fingerprint>
levelrail-cli apps errors why web <fingerprint> --markdown > issue.md
```

| Setting | Default | Variable |
| --- | --- | --- |
| `errors.suspect_commits`, commits listed and checked | 20 | `APP_ERROR_SUSPECT_COMMITS` |
| `errors.suspect_history`, commits read back to find the previous deploy | 100 | `APP_ERROR_SUSPECT_HISTORY` |
| `errors.suspect_timeout_seconds`, time for the git lookups | 10 | `APP_ERROR_SUSPECT_TIMEOUT_SECONDS` |

## CLI

```bash
levelrail-cli apps errors list web --status open --since 24h
levelrail-cli apps errors get web <fingerprint>
levelrail-cli apps errors why web <fingerprint>
levelrail-cli apps errors resolve web <fingerprint>
levelrail-cli apps errors ignore web <fingerprint>
levelrail-cli apps errors sourcemaps list web
```

## Retention and limits

- Events are scrubbed of values under keys such as `authorization`, `cookie`, `password`, `secret` and `token` before they are stored.
- Each issue keeps its newest 20 events (`APP_ERROR_EVENTS_PER_ISSUE`), each at most 64 KiB.
- Issues and events age out with the logs retention window (`APP_LOGS_RETENTION`).
- A request body is capped at 1 MiB after decompression; gzip is accepted.
- Each app may send 600 requests a minute (`APP_ERROR_INGEST_PER_MIN`). Past that the receiver answers 429 with `Retry-After`, which SDKs honor.
- Sessions, transactions, attachments and other envelope item types are accepted and ignored.

## Open a repository issue

**Open issue** on an error, or on a post-mortem action item, creates an issue on the app's GitHub, Gitea or Forgejo repository. Secrets are masked and `@` mentions are disabled before anything is sent.

If the repository is public, or its visibility cannot be read, nothing is created until you confirm. The CLI flag is `--confirm-public`. Over the API, `POST /api/v1/apps/{name}/errors/{fingerprint}/issue` and `POST /api/v1/incidents/{id}/postmortem/issues` answer `409` with code `confirm_public_repo` or `confirm_unknown_repo` until you repeat the request with `?confirm_public=true`.
